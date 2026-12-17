package main

import (
	"context"
	"log"
	"time"

	"github.com/deploydoubles/go-postgres/internal/database"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	conn, err := database.Connect(ctx)
	if err != nil {
		log.Fatal("migration database connection failed")
	}
	defer database.Close(conn)
	if database.Migrate(ctx, conn) != nil {
		log.Fatal("schema migration failed")
	}
	log.Print("schema migrations applied")
}
