package main

import (
	"context"
	"database/sql"
	"log"
	"os"

	"campus-resource-platform/backend/internal/common/catalog"
	"campus-resource-platform/backend/migrations"
	_ "github.com/go-sql-driver/mysql"
)

func main() {
	if len(os.Args) != 2 || os.Getenv("MYSQL_DSN") == "" {
		log.Fatal("usage: set MYSQL_DSN, then catalog-provision <rooms.json>")
	}
	input, err := os.Open(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	defer input.Close()
	db, err := sql.Open("mysql", os.Getenv("MYSQL_DSN"))
	if err != nil {
		log.Fatal("invalid MySQL configuration")
	}
	defer db.Close()
	ctx := context.Background()
	if err = migrations.Apply(ctx, db); err != nil {
		log.Fatal("could not apply catalog migrations")
	}
	if err = (catalog.Store{DB: db}).Provision(ctx, input); err != nil {
		log.Fatal(err)
	}
	log.Print("catalog provisioned")
}
