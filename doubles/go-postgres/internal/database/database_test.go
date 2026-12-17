package database

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestEmbeddedVersions(t *testing.T) {
	versions := Versions()
	if len(versions) != 1 || versions[0] != "001_initial.sql" {
		t.Fatal(versions)
	}
}

// Run only against the disposable double_test database, never an app database.
func TestMigrationsWithPostgres(t *testing.T) {
	if os.Getenv("DEPLOY_DOUBLE_DATABASE_TEST") != "1" {
		t.Skip("requires disposable Postgres database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	conn, err := Connect(ctx)
	if err != nil {
		t.Fatal("test database connection failed")
	}
	defer Close(conn)
	if conn.Config().Database != "double_test" {
		t.Fatal("integration test requires double_test database")
	}
	if pending, err := Pending(ctx, conn); err != nil || !pending {
		t.Fatal("fresh database must have pending migrations")
	}
	if err := Migrate(ctx, conn); err != nil {
		t.Fatal("first migration failed")
	}
	if pending, err := Pending(ctx, conn); err != nil || pending {
		t.Fatal("applied migrations still pending")
	}
	if err := Migrate(ctx, conn); err != nil {
		t.Fatal("repeated migration failed")
	}
	var count int
	if err := conn.QueryRow(ctx, "SELECT count(*) FROM deploy_double_migrations").Scan(&count); err != nil || count != len(Versions()) {
		t.Fatal("wrong migration count")
	}
	if _, err := conn.Exec(ctx, "INSERT INTO deploy_double_entries DEFAULT VALUES"); err != nil {
		t.Fatal("embedded schema was not applied")
	}
}
