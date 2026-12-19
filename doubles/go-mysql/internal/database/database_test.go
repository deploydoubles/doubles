package database

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

func TestEmbeddedVersions(t *testing.T) {
	versions := Versions()
	if len(versions) != 1 || versions[0] != "001_initial.sql" {
		t.Fatal(versions)
	}
}

// Run only against the disposable double_test database, never an app database.
func TestMigrationsWithMySQL(t *testing.T) {
	if os.Getenv("DEPLOY_DOUBLE_DATABASE_TEST") != "1" {
		t.Skip("requires disposable MySQL database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	conn, err := Connect(ctx)
	if err != nil {
		t.Fatal("test database connection failed")
	}
	defer Close(conn)
	var name string
	if err := conn.QueryRow(ctx, "SELECT DATABASE()").Scan(&name); err != nil || name != "double_test" {
		t.Fatal("integration test requires double_test database")
	}
	if pending, err := Pending(ctx, conn); err != nil || !pending {
		t.Fatal("fresh database must have pending migrations")
	}
	other, err := Connect(ctx)
	if err != nil {
		t.Fatal("second test connection failed")
	}
	defer Close(other)
	done := make(chan error, 1)
	go func() { done <- Migrate(ctx, other) }()
	firstErr, secondErr := Migrate(ctx, conn), <-done
	if firstErr != nil || secondErr != nil {
		t.Fatal("concurrent first migrations failed")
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
	if _, err := conn.Exec(ctx, "INSERT INTO deploy_double_entries () VALUES ()"); err != nil {
		t.Fatal("embedded schema was not applied")
	}
	var createdAt time.Time
	if err := conn.QueryRow(ctx, "SELECT created_at FROM deploy_double_entries LIMIT 1").Scan(&createdAt); err != nil || createdAt.IsZero() {
		t.Fatal("DATETIME did not scan into time.Time")
	}
	// Simulate interrupted DDL: the table exists but its version was not recorded.
	if _, err := conn.Exec(ctx, "DELETE FROM deploy_double_migrations"); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, conn); err != nil {
		t.Fatal("interrupted migration was not retryable")
	}
}

func cleanEnv(t *testing.T) {
	t.Helper()
	for _, name := range []string{"DATABASE_URL", "DB_HOST", "DB_PORT", "DB_DATABASE", "DB_USERNAME", "DB_PASSWORD", "MYSQL_HOST", "MYSQL_PORT", "MYSQL_DATABASE", "MYSQL_USER", "MYSQL_PASSWORD"} {
		value, exists := os.LookupEnv(name)
		_ = os.Unsetenv(name)
		t.Cleanup(func() {
			if exists {
				_ = os.Setenv(name, value)
			} else {
				_ = os.Unsetenv(name)
			}
		})
	}
}

func TestDSN(t *testing.T) {
	cleanEnv(t)
	for key, value := range map[string]string{"MYSQL_HOST": "::1", "MYSQL_PORT": "3307", "MYSQL_DATABASE": "double test", "MYSQL_USER": "user", "MYSQL_PASSWORD": "p:@ss/?&"} {
		t.Setenv(key, value)
	}
	check := func(user, password, addr, name string) {
		t.Helper()
		dsn, err := DSN()
		if err != nil {
			t.Fatal(err)
		}
		c, err := mysql.ParseDSN(dsn)
		if err != nil {
			t.Fatal("invalid DSN")
		}
		if c.User != user || c.Passwd != password || c.Addr != addr || c.DBName != name || !c.ParseTime || c.Net != "tcp" {
			t.Fatal("DSN settings did not roundtrip")
		}
	}
	check("user", "p:@ss/?&", "[::1]:3307", "double test")
	t.Setenv("DB_PORT", "")
	check("user", "p:@ss/?&", "[::1]:3307", "double test")
	for key, value := range map[string]string{"DB_HOST": "db.example", "DB_PORT": "3308", "DB_DATABASE": "other", "DB_USERNAME": "override", "DB_PASSWORD": ""} {
		t.Setenv(key, value)
	}
	check("override", "", "db.example:3308", "other")
	t.Setenv("DB_PORT", "bad-secret-port")
	if _, err := DSN(); err == nil || err.Error() != "invalid database port" {
		t.Fatal("invalid port was not rejected safely")
	}
	for _, dsn := range []string{"u:p@tcp(host:3306)/db?parseTime=true&timeout=2s", "u:p@tcp(host:3306)/db"} {
		t.Setenv("DATABASE_URL", dsn)
		if got, err := DSN(); err != nil || got != dsn {
			t.Fatal("DATABASE_URL was changed")
		}
	}
}

func TestURLFormIsUnsupported(t *testing.T) {
	cleanEnv(t)
	t.Setenv("DATABASE_URL", "mysql://user:password@localhost:3306/double?parseTime=true")
	if conn, err := Connect(context.Background()); err == nil {
		Close(conn)
		t.Fatal("mysql:// URL was accepted")
	}
}
