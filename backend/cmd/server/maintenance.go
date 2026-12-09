package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"time"

	"campus-resource-platform/backend/internal/common/catalog"
	"campus-resource-platform/backend/internal/identity"
	"campus-resource-platform/backend/internal/maintenance"
	maintenancedev "campus-resource-platform/backend/internal/maintenance/dev"
	"github.com/gin-gonic/gin"
)

func registerMaintenance(router *gin.Engine, db *sql.DB, store *identity.Store) error {
	if os.Getenv("M3_ENABLED") != "true" {
		return nil
	}
	// The current catalog/transaction-event providers are explicit development
	// adapters. Fail closed instead of quietly using them as production services.
	if os.Getenv("M3_DEV_MODE") != "true" || os.Getenv("M1_DEV_MODE") != "true" {
		return fmt.Errorf("M3 requires explicit M3_DEV_MODE=true until shared catalog/events are connected")
	}
	var rooms maintenance.Catalog
	if os.Getenv("M2_ENABLED") == "true" {
		rooms = maintenanceCatalog{store: catalog.Store{DB: db}}
	} else {
		fixture, err := maintenancedev.LoadCatalog(os.Getenv("M3_DEV_FIXTURE"))
		if err != nil {
			return err
		}
		rooms = fixture
	}
	staff, e := maintenancedev.LoadStaff(os.Getenv("M3_DEV_STAFF_FIXTURE"))
	if e != nil {
		return e
	}
	directory := &maintenancedev.Directory{Store: store, StudentReporting: os.Getenv("M3_DEV_STUDENT_REPORTING") == "true", Staff: staff}
	service := maintenance.New(db, rooms, maintenancedev.Events{Directory: directory})
	service.Development = true
	service.People = directory
	service.Supervisors = directory
	service.NotificationRecipients = directory
	mail, e := maintenancedev.LoadNotificationMail(os.Getenv("M3_DEV_SMTP_ADDR"), os.Getenv("M3_DEV_NOTIFICATION_RECIPIENTS"))
	if e != nil {
		return e
	}
	if mail != nil {
		service.NotificationSender = mail
	}
	endpoint, token := os.Getenv("M3_RESOURCE_URL"), os.Getenv("M3_SERVICE_TOKEN")
	if endpoint != "" || token != "" {
		resource, err := maintenance.NewHTTPResources(endpoint, token)
		if err != nil {
			return err
		}
		service.Resources = resource
	}
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			if err := service.Sweep(ctx); err != nil {
				log.Print("M3 background processing did not commit; persisted work will be retried")
			}
			if err := service.DispatchNotifications(ctx); err != nil {
				log.Print("M3 notification processing incomplete; persisted work will be retried")
			}
			cancel()
		}
	}()
	service.Register(router, directory.Authenticate)
	return nil
}

type maintenanceCatalog struct{ store catalog.Store }

func (c maintenanceCatalog) Rooms(ctx context.Context) ([]maintenance.Room, error) {
	rooms, err := c.store.Rooms(ctx, nil)
	if err != nil {
		return nil, err
	}
	result := make([]maintenance.Room, 0, len(rooms))
	for _, r := range rooms {
		room := maintenance.Room{ID: r.ID, Name: r.Name, Area: r.Area, Department: r.Department, Status: string(r.Status)}
		for _, s := range r.Seats {
			room.Seats = append(room.Seats, maintenance.Seat{ID: s.ID, Label: s.Label})
		}
		result = append(result, room)
	}
	return result, nil
}
