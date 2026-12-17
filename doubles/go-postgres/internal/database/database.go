// Package database provides the app connection and embedded versioned migrations.
package database

import (
	"context"
	"embed"
	"os"
	"sort"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

//go:embed migrations/*.sql
var migrations embed.FS

func Connect(ctx context.Context) (*pgx.Conn, error) {
	c, err := pgx.ParseConfig(os.Getenv("DATABASE_URL"))
	if err != nil {
		return nil, err
	}
	// With no URL, pgx reads PGHOST, PGPORT, PGDATABASE, PGUSER and
	// PGPASSWORD. DB_* variables are also accepted, taking precedence over PG*.
	if os.Getenv("DATABASE_URL") == "" {
		for name, target := range map[string]*string{"DB_HOST": &c.Host, "DB_DATABASE": &c.Database, "DB_USERNAME": &c.User, "DB_PASSWORD": &c.Password} {
			if value, ok := os.LookupEnv(name); ok {
				*target = value
			}
		}
		if value := os.Getenv("DB_PORT"); value != "" {
			port, err := strconv.ParseUint(value, 10, 16)
			if err != nil {
				return nil, err
			}
			c.Port = uint16(port)
		}
		// Fallbacks were derived before the DB_* overrides and may name the
		// old address. Do not retry an unrelated service on connection failure.
		if os.Getenv("DB_HOST") != "" || os.Getenv("DB_PORT") != "" {
			c.Fallbacks = nil
		}
	}
	c.ConnectTimeout = 5 * time.Second
	return pgx.ConnectConfig(ctx, c)
}

func Close(conn *pgx.Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = conn.Close(ctx)
}

func Versions() []string {
	files, _ := migrations.ReadDir("migrations")
	var names []string
	for _, file := range files {
		if !file.IsDir() {
			names = append(names, file.Name())
		}
	}
	sort.Strings(names)
	return names
}

func Pending(ctx context.Context, conn *pgx.Conn) (bool, error) {
	var exists bool
	if err := conn.QueryRow(ctx, "SELECT to_regclass('public.deploy_double_migrations') IS NOT NULL").Scan(&exists); err != nil {
		return false, err
	}
	if !exists {
		return true, nil
	}
	for _, version := range Versions() {
		var applied bool
		if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM deploy_double_migrations WHERE version = $1)", version).Scan(&applied); err != nil {
			return false, err
		}
		if !applied {
			return true, nil
		}
	}
	return false, nil
}

func Migrate(ctx context.Context, conn *pgx.Conn) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// Serializes simultaneous release commands; all DDL and its version record
	// commit together, so a failed migration is safe to retry.
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(174021221)"); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "CREATE TABLE IF NOT EXISTS deploy_double_migrations (version TEXT PRIMARY KEY)"); err != nil {
		return err
	}
	for _, version := range Versions() {
		var applied bool
		if err = tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM deploy_double_migrations WHERE version = $1)", version).Scan(&applied); err != nil {
			return err
		}
		if applied {
			continue
		}
		sql, err := migrations.ReadFile("migrations/" + version)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, string(sql)); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "INSERT INTO deploy_double_migrations (version) VALUES ($1)", version); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
