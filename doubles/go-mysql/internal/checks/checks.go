// Package checks runs inside checks and maps failures to fixed, safe report text.
package checks

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/deploydoubles/go-mysql/internal/config"
	"github.com/deploydoubles/go-mysql/internal/database"
	"github.com/deploydoubles/go-mysql/internal/store"
	"github.com/go-sql-driver/mysql"
)

type Result struct {
	Status     string `json:"status"`
	Expected   string `json:"expected,omitempty"`
	Observed   string `json:"observed,omitempty"`
	Code       string `json:"code,omitempty"`
	Detail     string `json:"detail,omitempty"`
	Hint       string `json:"hint,omitempty"`
	RetryAfter int    `json:"retry_after,omitempty"`
	CheckedAt  string `json:"checked_at,omitempty"`
}

var hints = map[string]string{
	"database_unreachable":        "The database did not accept a connection. Check that it is running and that the app's connection settings point to it.",
	"database_auth_failed":        "The database rejected the app's credentials. Check the database username and password the app is configured with.",
	"database_missing":            "The configured database does not exist. Create it, or point the app at the right database name.",
	"database_migrations_pending": "Migrations have not been applied to this database. Run the app's migrations as part of the release.",
	"database_write_failed":       "The app connected but could not write and read back a value. Check that its database user may create temporary tables and insert rows.",
	"database_write_unsupported":  "The database server does not support temporary tables, so the write test was skipped. Nothing to do unless the app's own writes fail.",
	"database_engine_mismatch":    "The app is connected to a different database engine than it declares. Check which database the platform attached and the app's connection settings.",
	"database_error":              "The database check failed with an unexpected error. Check the app's own logs for the cause.",
	"scheduler_not_running":       "The scheduled checks have not run for this release. Start the app's scheduler for this release.",
	"scheduler_results_stale":     "The scheduled checks stopped running more than three minutes ago. Check that the app's scheduler is still running.",
	"scheduler_release_mismatch":  "Schedulers from more than one release ran in the same minute, so scheduled jobs run twice. Stop the previous release's scheduler.",
	"report_store_unwritable":     "The deploy report could not write to its result store, so no check can be timed. Check that the app's storage directory exists and is writable by the web process and the scheduler.",
	"storage_not_writable":        "The app could not write to its persistent storage. Check that the storage directory exists, is writable and is shared between releases.",
	"env_missing":                 "Required environment variables are missing. Set them in the app's environment and redeploy.",
}

func Pass(detail string) Result { return Result{Status: "pass", Detail: detail} }
func Fail(code string) Result   { return Result{Status: "fail", Code: code, Hint: hints[code]} }
func Pending() Result {
	return Result{Status: "pending", RetryAfter: 30, Detail: "waiting for the next scheduled run"}
}
func At(r Result, now int64) Result {
	r.CheckedAt = time.Unix(now, 0).UTC().Format(time.RFC3339)
	return r
}

// DatabaseCode examines error types, numbers and SQLSTATE only. Driver messages never
// enter results or logs, even when they contain credentials or server details.
func DatabaseCode(err error, connecting bool) string {
	var driver *mysql.MySQLError
	if errors.As(err, &driver) {
		switch driver.Number {
		case 1044, 1045, 1698:
			return "database_auth_failed"
		case 1049:
			return "database_missing"
		case 2002, 2003, 2005, 2006, 2013:
			return "database_unreachable"
		case 1146:
			return "database_migrations_pending"
		}
		state := string(driver.SQLState[:])
		switch {
		case state == "3D000":
			return "database_missing"
		case strings.HasPrefix(state, "28"):
			return "database_auth_failed"
		case strings.HasPrefix(state, "08"):
			return "database_unreachable"
		case state == "42S02":
			return "database_migrations_pending"
		}
		return "database_error"
	}
	var network net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &network) || connecting {
		return "database_unreachable"
	}
	return "database_error"
}

var mysqlVersion = regexp.MustCompile(`^([0-9]+)\.([0-9]+)`)
var mariaVersion = regexp.MustCompile(`(?i)([0-9]+)\.([0-9]+)\.[0-9]+-MariaDB`)

func Engine(banner string) string {
	engine := "mysql"
	parts := mysqlVersion.FindStringSubmatch(banner)
	if strings.Contains(strings.ToLower(banner), "mariadb") {
		engine = "mariadb"
		if maria := mariaVersion.FindStringSubmatch(banner); maria != nil {
			parts = maria
		}
	}
	if parts == nil {
		return "unknown"
	}
	return engine + " " + parts[1] + "." + parts[2]
}

type Connection interface {
	Exec(context.Context, string, ...any) (sql.Result, error)
	QueryRow(context.Context, string, ...any) database.Row
}

func Database(ctx context.Context) Result {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	conn, err := database.Connect(ctx)
	if err != nil {
		r := Fail(DatabaseCode(err, true))
		r.Expected = "mysql"
		return r
	}
	defer database.Close(conn)
	return DatabaseWork(ctx, conn, func() (bool, error) { return database.Pending(ctx, conn) })
}

func DatabaseWork(ctx context.Context, conn Connection, pending func() (bool, error)) Result {
	var banner string
	if err := conn.QueryRow(ctx, "SELECT version()").Scan(&banner); err != nil {
		r := Fail(DatabaseCode(err, false))
		r.Expected = "mysql"
		return r
	}
	observed := Engine(banner)
	result := func(r Result) Result { r.Expected, r.Observed = "mysql", observed; return r }
	if observed == "unknown" {
		return result(Fail("database_engine_mismatch"))
	}
	missing, err := pending()
	if err != nil {
		return result(Fail(DatabaseCode(err, false)))
	}
	if missing {
		return result(Fail("database_migrations_pending"))
	}
	if _, err = conn.Exec(ctx, "CREATE TEMPORARY TABLE deploy_report_probe (v VARCHAR(32), created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4"); err != nil {
		var driver *mysql.MySQLError
		if errors.As(err, &driver) && (driver.Number == 1235 || driver.Number == 1787 || string(driver.SQLState[:]) == "0A000") {
			r := Fail("database_write_unsupported")
			r.Status = "skip"
			return result(r)
		}
		return result(Fail("database_write_failed"))
	}
	// This fresh session is closed by the caller, which also removes its temp table.
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return result(Fail("database_write_failed"))
	}
	value := hex.EncodeToString(random[:])
	if _, err = conn.Exec(ctx, "INSERT INTO deploy_report_probe (v) VALUES (?)", value); err != nil {
		return result(Fail("database_write_failed"))
	}
	var read string
	var createdAt time.Time
	if err = conn.QueryRow(ctx, "SELECT v, created_at FROM deploy_report_probe").Scan(&read, &createdAt); err != nil || read != value || createdAt.IsZero() {
		return result(Fail("database_write_failed"))
	}
	return result(Pass("connected; no migrations pending; write then read ok"))
}

func Env(names []string, getenv func(string) string) Result {
	var missing []string
	for _, name := range names {
		if config.ValidEnvName(name) && getenv(name) == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		r := Fail("env_missing")
		r.Detail = "missing: " + strings.Join(missing, ", ")
		return r
	}
	return Pass(fmt.Sprintf("%d of %d required variables present", len(names), len(names)))
}

func Storage(directory, commit string) Result {
	s := store.Store{Directory: directory}
	var marker struct {
		Releases []string `json:"releases"`
	}
	s.Read("marker", &marker)
	key, found := store.Key(commit), false
	for _, release := range marker.Releases {
		if release == key {
			found = true
		}
	}
	if !found {
		marker.Releases = append(marker.Releases, key)
	}
	if len(marker.Releases) > 20 {
		marker.Releases = marker.Releases[len(marker.Releases)-20:]
	}
	if s.Write("marker", marker) != nil {
		return Fail("storage_not_writable")
	}
	var read struct {
		Releases []string `json:"releases"`
	}
	if !s.Read("marker", &read) {
		return Fail("storage_not_writable")
	}
	for _, release := range read.Releases {
		if release == key {
			return Pass(fmt.Sprintf("writable; markers from %d releases present", len(read.Releases)))
		}
	}
	return Fail("storage_not_writable")
}

func Run(ctx context.Context, c config.Config, commit string) map[string]Result {
	return map[string]Result{
		"database": Database(ctx),
		"storage":  Storage(c.MarkerPath(), commit),
		"env":      Env(c.Checks["env"].Required, os.Getenv),
	}
}
