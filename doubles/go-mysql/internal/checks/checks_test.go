package checks

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/deploydoubles/go-mysql/internal/database"
	"github.com/deploydoubles/go-mysql/internal/store"
	"github.com/go-sql-driver/mysql"
)

func TestDatabaseCodesNeverUseMessages(t *testing.T) {
	for number, want := range map[uint16]string{1044: "database_auth_failed", 1045: "database_auth_failed", 1698: "database_auth_failed", 1049: "database_missing", 2002: "database_unreachable", 2003: "database_unreachable", 2005: "database_unreachable", 2006: "database_unreachable", 2013: "database_unreachable", 1146: "database_migrations_pending", 9999: "database_error"} {
		err := fmt.Errorf("wrapper: %w", &mysql.MySQLError{Number: number, Message: "secret connection details"})
		if got := DatabaseCode(err, true); got != want {
			t.Errorf("%d: got %s want %s", number, got, want)
		}
		if strings.Contains(Fail(want).Hint, "secret") {
			t.Fatal("driver text escaped")
		}
	}
	for state, want := range map[string]string{"28000": "database_auth_failed", "3D000": "database_missing", "08006": "database_unreachable", "42S02": "database_migrations_pending", "HY000": "database_error"} {
		var code [5]byte
		copy(code[:], state)
		if got := DatabaseCode(&mysql.MySQLError{SQLState: code}, false); got != want {
			t.Errorf("%s: %s", state, got)
		}
	}
	if got := DatabaseCode(context.DeadlineExceeded, false); got != "database_unreachable" {
		t.Fatal(got)
	}
	if got := DatabaseCode(errors.New("secret"), false); got != "database_error" {
		t.Fatal(got)
	}
}

type fakeRow struct {
	value     string
	err       error
	createdAt time.Time
}

func (r fakeRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	*(dest[0].(*string)) = r.value
	if len(dest) > 1 {
		*(dest[1].(*time.Time)) = r.createdAt
	}
	return nil
}

type fakeConnection struct {
	banner, value string
	createErr     error
	readWrong     bool
	readErr       error
	zeroTime      bool
	statements    []string
}

func (c *fakeConnection) QueryRow(_ context.Context, query string, _ ...any) database.Row {
	if query == "SELECT version()" {
		return fakeRow{value: c.banner}
	}
	if c.readWrong {
		return fakeRow{value: "wrong"}
	}
	createdAt := time.Now()
	if c.zeroTime {
		createdAt = time.Time{}
	}
	return fakeRow{value: c.value, createdAt: createdAt, err: c.readErr}
}
func (c *fakeConnection) Exec(_ context.Context, query string, args ...any) (sql.Result, error) {
	c.statements = append(c.statements, query)
	if strings.HasPrefix(query, "CREATE TEMPORARY") {
		return nil, c.createErr
	}
	if len(args) > 0 {
		c.value = args[0].(string)
	}
	return nil, nil
}

func TestDatabaseCheck(t *testing.T) {
	for _, tc := range []struct {
		name, banner string
		pending      bool
		createErr    error
		wrong        bool
		status, code string
	}{
		{"roundtrip", "8.4.7-secret platform", false, nil, false, "pass", ""},
		{"mariadb", "5.5.5-10.11.6-MariaDB-1:10.11.6+maria~secret", false, nil, false, "pass", ""},
		{"migrations", "8.4.7", true, nil, false, "fail", "database_migrations_pending"},
		{"engine", "other-engine with secret", false, nil, false, "fail", "database_engine_mismatch"},
		{"unsupported", "8.4.7", false, &mysql.MySQLError{Number: 1235}, false, "skip", "database_write_unsupported"},
		{"unsupported transaction", "8.4.7", false, &mysql.MySQLError{Number: 1787}, false, "skip", "database_write_unsupported"},
		{"readonly", "8.4.7", false, errors.New("secret"), false, "fail", "database_write_failed"},
		{"wrong read", "8.4.7", false, nil, true, "fail", "database_write_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn := &fakeConnection{banner: tc.banner, createErr: tc.createErr, readWrong: tc.wrong}
			r := DatabaseWork(context.Background(), conn, func() (bool, error) { return tc.pending, nil })
			if r.Status != tc.status || r.Code != tc.code {
				t.Fatalf("%+v", r)
			}
			if r.Expected != "mysql" {
				t.Fatal(r)
			}
			if strings.Contains(r.Observed+r.Detail+r.Hint, "secret") {
				t.Fatal("unsafe text")
			}
			if tc.pending && len(conn.statements) != 0 {
				t.Fatal("pending migration must prevent write test")
			}
		})
	}
}

func TestEngine(t *testing.T) {
	for banner, want := range map[string]string{
		"8.0.44": "mysql 8.0", "8.4.7-secret": "mysql 8.4",
		"11.4.13-MariaDB-log":                          "mariadb 11.4",
		"5.5.5-10.11.6-MariaDB-1:10.11.6+maria~secret": "mariadb 10.11",
		"other secret":                                 "unknown",
	} {
		if got := Engine(banner); got != want {
			t.Errorf("got %s want %s", got, want)
		}
	}
}

func TestDatabaseDateReadFailure(t *testing.T) {
	for _, conn := range []*fakeConnection{
		{banner: "8.4.7", readErr: errors.New("unsupported Scan into time.Time: secret")},
		{banner: "8.4.7", zeroTime: true},
	} {
		if r := DatabaseWork(context.Background(), conn, func() (bool, error) { return false, nil }); r.Code != "database_write_failed" {
			t.Fatal(r)
		}
	}
}

// Run after migrations, only against a disposable double_test database.
func TestDatabaseWithMySQL(t *testing.T) {
	if os.Getenv("DEPLOY_DOUBLE_CHECK_TEST") != "1" {
		t.Skip("requires migrated disposable MySQL or MariaDB database")
	}
	ctx := context.Background()
	conn, err := database.Connect(ctx)
	if err != nil {
		t.Fatal("test database connection failed")
	}
	var name string
	err = conn.QueryRow(ctx, "SELECT DATABASE()").Scan(&name)
	database.Close(conn)
	if err != nil || name != "double_test" {
		t.Fatal("integration test requires double_test database")
	}
	if r := Database(ctx); r.Status != "pass" || r.Expected != "mysql" {
		t.Fatal(r)
	} else {
		t.Logf("database check: expected=%s observed=%s status=%s", r.Expected, r.Observed, r.Status)
	}
	dsn, err := database.DSN()
	if err != nil {
		t.Fatal(err)
	}
	c, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal("test DSN invalid")
	}
	c.ParseTime = false
	t.Setenv("DATABASE_URL", c.FormatDSN())
	if r := Database(ctx); r.Code != "database_write_failed" {
		t.Fatal("missing parseTime did not fail the check", r)
	} else {
		t.Logf("missing parseTime control: %s", r.Code)
	}
}

func TestEnvAndStorage(t *testing.T) {
	r := Env([]string{"APP_ENV"}, func(string) string { return "" })
	if r.Code != "env_missing" || r.Detail != "missing: APP_ENV" {
		t.Fatal(r)
	}
	if r := Env([]string{"APP_ENV"}, func(string) string { return "secret-value" }); r.Status != "pass" || strings.Contains(r.Detail, "secret") {
		t.Fatal(r)
	}
	dir := t.TempDir()
	for _, commit := range []string{"a", "b", "a"} {
		if r := Storage(dir, commit); r.Status != "pass" {
			t.Fatal(r)
		}
	}
	var marker struct {
		Releases []string `json:"releases"`
	}
	if !(store.Store{Directory: dir}).Read("marker", &marker) || strings.Join(marker.Releases, ",") != "a,b" {
		t.Fatal(marker)
	}
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if r := Storage(file, "a"); r.Code != "storage_not_writable" {
		t.Fatal(r)
	}
}
