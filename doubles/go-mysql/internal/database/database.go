// Package database provides the app connection and embedded versioned migrations.
package database

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

//go:embed migrations/*.sql
var migrations embed.FS

// DSN returns DATABASE_URL unchanged. Despite its name, it must be a driver DSN.
func DSN() (string, error) {
	if value := os.Getenv("DATABASE_URL"); value != "" {
		return value, nil
	}
	setting := func(primary, fallback, defaultValue string) string {
		if value, ok := os.LookupEnv(primary); ok {
			return value
		}
		if value, ok := os.LookupEnv(fallback); ok {
			return value
		}
		return defaultValue
	}
	port := os.Getenv("DB_PORT")
	if port == "" {
		port = os.Getenv("MYSQL_PORT")
	}
	if port == "" {
		port = "3306"
	}
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return "", fmt.Errorf("invalid database port")
	}
	c := mysql.Config{
		User:   setting("DB_USERNAME", "MYSQL_USER", "root"),
		Passwd: setting("DB_PASSWORD", "MYSQL_PASSWORD", ""),
		Net:    "tcp", Addr: net.JoinHostPort(setting("DB_HOST", "MYSQL_HOST", "localhost"), port),
		DBName:    setting("DB_DATABASE", "MYSQL_DATABASE", ""),
		ParseTime: true, AllowNativePasswords: true, Timeout: 5 * time.Second,
	}
	return c.FormatDSN(), nil
}

type Row interface{ Scan(...any) error }

// Connection owns one session: temporary tables and advisory locks must stay on it.
type Connection struct {
	conn *sql.Conn
	db   *sql.DB
}

func (c *Connection) Exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return c.conn.ExecContext(ctx, query, args...)
}
func (c *Connection) QueryRow(ctx context.Context, query string, args ...any) Row {
	return c.conn.QueryRowContext(ctx, query, args...)
}

func Connect(ctx context.Context) (*Connection, error) {
	dsn, err := DSN()
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, err := db.Conn(ctx)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Connection{conn: conn, db: db}, nil
}

func Close(conn *Connection) {
	_ = conn.conn.Close()
	_ = conn.db.Close()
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

func Pending(ctx context.Context, conn *Connection) (bool, error) {
	var exists bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'deploy_double_migrations')").Scan(&exists); err != nil {
		return false, err
	}
	if !exists {
		return true, nil
	}
	for _, version := range Versions() {
		var applied bool
		if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM deploy_double_migrations WHERE version = ?)", version).Scan(&applied); err != nil {
			return false, err
		}
		if !applied {
			return true, nil
		}
	}
	return false, nil
}

func Migrate(ctx context.Context, conn *Connection) error {
	// MySQL DDL commits implicitly. Serialize on this session, make each DDL
	// statement idempotent, and record a version only after all its statements pass.
	var locked sql.NullInt64
	if err := conn.QueryRow(ctx, "SELECT GET_LOCK('deploy_double_migrations', 30)").Scan(&locked); err != nil {
		return err
	}
	if !locked.Valid || locked.Int64 != 1 {
		return fmt.Errorf("migration lock unavailable")
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, _ = conn.Exec(cleanup, "SELECT RELEASE_LOCK('deploy_double_migrations')")
	}()
	if _, err := conn.Exec(ctx, "CREATE TABLE IF NOT EXISTS deploy_double_migrations (version VARCHAR(255) PRIMARY KEY) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4"); err != nil {
		return err
	}
	for _, version := range Versions() {
		var applied bool
		if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM deploy_double_migrations WHERE version = ?)", version).Scan(&applied); err != nil {
			return err
		}
		if applied {
			continue
		}
		migration, err := migrations.ReadFile("migrations/" + version)
		if err != nil {
			return err
		}
		// Embedded migrations contain simple statements without semicolons in literals.
		// Execute separately so supplied DSNs need not enable multiStatements.
		for _, statement := range strings.Split(string(migration), ";") {
			if strings.TrimSpace(statement) == "" {
				continue
			}
			if _, err = conn.Exec(ctx, statement); err != nil {
				return err
			}
		}
		if _, err = conn.Exec(ctx, "INSERT INTO deploy_double_migrations (version) VALUES (?)", version); err != nil {
			return err
		}
	}
	return nil
}
