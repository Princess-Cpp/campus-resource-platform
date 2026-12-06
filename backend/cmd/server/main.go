package main

import (
	"campus-resource-platform/backend/internal/booking"
	"campus-resource-platform/backend/internal/classroom"
	"campus-resource-platform/backend/internal/dev"
	"campus-resource-platform/backend/internal/identity"
	"campus-resource-platform/backend/migrations"
	"context"
	"database/sql"
	"embed"
	"github.com/gin-gonic/gin"
	_ "github.com/go-sql-driver/mysql"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"strings"
	"time"
)

//go:embed webdist/*
var web embed.FS

func main() {
	if os.Getenv("M1_DEV_MODE") != "true" {
		log.Fatal("M1_DEV_MODE=true is required until M2 identity/catalog is integrated")
	}
	secret := os.Getenv("M1_CODE_SECRET")
	if len(secret) < 32 {
		log.Fatal("M1_CODE_SECRET must contain 32 bytes")
	}
	f, e := dev.Load(os.Getenv("M1_DEV_FIXTURE"))
	if e != nil {
		log.Fatal(e)
	}
	db, e := sql.Open("mysql", os.Getenv("MYSQL_DSN"))
	if e != nil {
		log.Fatal(e)
	}
	defer db.Close()
	db.SetMaxOpenConns(20)
	ctx := context.Background()
	if e = db.PingContext(ctx); e != nil {
		log.Fatal(e)
	}
	if e = migrations.Apply(ctx, db); e != nil {
		log.Fatal(e)
	}
	identityStore := identity.New(db, os.Getenv("COOKIE_SECURE") == "true")
	if os.Getenv("AUTH_DEV_SEED") == "true" {
		password := os.Getenv("AUTH_DEV_PASSWORD")
		if password == "" {
			log.Fatal("AUTH_DEV_PASSWORD is required when AUTH_DEV_SEED=true")
		}
		if e = identityStore.SeedDevelopment(ctx, password); e != nil {
			log.Fatal(e)
		}
	}
	identityHTTP := &identity.HTTP{Store: identityStore}
	s := booking.New(db, f, []byte(secret))
	r := s.Router(bookingAuthenticate(identityStore, f), identityHTTP.CSRFMiddleware())
	identityHTTP.Register(r)
	if e = registerMaintenance(r, db, identityStore); e != nil {
		log.Fatal(e)
	}
	if os.Getenv("M2_ENABLED") == "true" {
		fixtureDirectory, err := dev.LoadClassroom(os.Getenv("M1_DEV_FIXTURE"))
		if err != nil {
			log.Fatal(err)
		}
		base, token := os.Getenv("M2_RESOURCE_URL"), os.Getenv("M2_SERVICE_TOKEN")
		if base == "" || token == "" {
			log.Fatal("M2_RESOURCE_URL and M2_SERVICE_TOKEN are required")
		}
		directory := &classroomDirectory{identity: identityStore, fixture: fixtureDirectory}
		classroomService := classroom.New(db, directory, &classroom.HTTPResources{BaseURL: base, Token: token})
		classroomService.Policy = fixtureDirectory.Policy
		classroomService.Register(r)
		if os.Getenv("M3_ENABLED") == "true" {
			impactToken := os.Getenv("M1_IMPACT_SERVICE_TOKEN")
			if impactToken == os.Getenv("M2_SERVICE_TOKEN") || impactToken == os.Getenv("M3_SERVICE_TOKEN") {
				log.Fatal("impact delivery token must be separate from resource service tokens")
			}
			if _, exists := f.Tokens[impactToken]; exists {
				log.Fatal("impact delivery token must not reuse fixture credentials")
			}
			if e = classroomService.RegisterMaintenanceImpacts(r, impactToken); e != nil {
				log.Fatal(e)
			}
			endpoint := os.Getenv("M2_IMPACT_URL")
			if endpoint == "" {
				endpoint = os.Getenv("M2_RESOURCE_URL")
			}
			s.ImpactSender, e = booking.NewHTTPImpactSender(endpoint, impactToken)
			if e != nil {
				log.Fatal(e)
			}
		}
		go func() {
			ticker := time.NewTicker(2 * time.Second)
			defer ticker.Stop()
			for range ticker.C {
				if err := classroomService.Tick(ctx); err != nil {
					log.Printf("M2 task error: %v", err)
				}
			}
		}()
	}
	webRoot, e := fs.Sub(web, "webdist")
	if e != nil {
		log.Fatal(e)
	}
	static := http.FileServer(http.FS(webRoot))
	r.NoRoute(func(c *gin.Context) {
		p := c.Request.URL.Path
		if strings.HasPrefix(p, "/api/") {
			c.Status(404)
			return
		}
		// 前端使用 History 路由：无扩展名且不存在的路径回退到 index.html，缺失的静态资源仍返回 404。
		if _, e := fs.Stat(webRoot, strings.TrimPrefix(path.Clean(p), "/")); e != nil && path.Ext(p) == "" {
			c.Request.URL.Path = "/"
		}
		static.ServeHTTP(c.Writer, c.Request)
	})
	go func() {
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		run := func() {
			if e := s.Tick(ctx); e != nil {
				log.Printf("M1 task retry: %v", e)
			}
			if e := s.DeliverMaintenanceImpacts(ctx); e != nil {
				log.Printf("M1 maintenance impact delivery: %v", e)
			}
		}
		run() // Drain persisted work after startup or restart.
		for range t.C {
			run()
		}
	}()
	addr := os.Getenv("LISTEN_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	log.Printf("M1 development server on %s", addr)
	log.Fatal((&http.Server{Addr: addr, Handler: r, ReadHeaderTimeout: 5 * time.Second}).ListenAndServe())
}

