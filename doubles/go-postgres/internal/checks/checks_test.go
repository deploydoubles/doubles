package checks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/deploydoubles/go-postgres/internal/store"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestDatabaseCodesNeverUseMessages(t *testing.T) {
	for state, want := range map[string]string{"28P01": "database_auth_failed", "28000": "database_auth_failed", "3D000": "database_missing", "08006": "database_unreachable", "57P03": "database_unreachable", "42P01": "database_migrations_pending", "XX000": "database_error"} {
		err := fmt.Errorf("wrapper: %w", &pgconn.PgError{Code: state, Message: "secret connection details"})
		if got := DatabaseCode(err, true); got != want {
			t.Errorf("%s: got %s want %s", state, got, want)
		}
		if strings.Contains(Fail(want).Hint, "secret") {
			t.Fatal("driver text escaped")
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
	value string
	err   error
}

func (r fakeRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	*(dest[0].(*string)) = r.value
	return nil
}

type fakeConnection struct {
	banner, value string
	createErr     error
	readWrong     bool
	statements    []string
}

func (c *fakeConnection) QueryRow(_ context.Context, query string, _ ...any) pgx.Row {
	if query == "SELECT version()" {
		return fakeRow{value: c.banner}
	}
	if c.readWrong {
		return fakeRow{value: "wrong"}
	}
	return fakeRow{value: c.value}
}
func (c *fakeConnection) Exec(_ context.Context, query string, args ...any) (pgconn.CommandTag, error) {
	c.statements = append(c.statements, query)
	if strings.HasPrefix(query, "CREATE TEMPORARY") {
		return pgconn.CommandTag{}, c.createErr
	}
	if len(args) > 0 {
		c.value = args[0].(string)
	}
	return pgconn.CommandTag{}, nil
}

func TestDatabaseCheck(t *testing.T) {
	for _, tc := range []struct {
		name, banner string
		pending      bool
		createErr    error
		wrong        bool
		status, code string
	}{
		{"roundtrip", "PostgreSQL 17.6 on secret platform", false, nil, false, "pass", ""},
		{"migrations", "PostgreSQL 17.6", true, nil, false, "fail", "database_migrations_pending"},
		{"engine", "other-engine with secret", false, nil, false, "fail", "database_engine_mismatch"},
		{"unsupported", "PostgreSQL 17.6", false, &pgconn.PgError{Code: "0A000"}, false, "skip", "database_write_unsupported"},
		{"readonly", "PostgreSQL 17.6", false, errors.New("secret"), false, "fail", "database_write_failed"},
		{"wrong read", "PostgreSQL 17.6", false, nil, true, "fail", "database_write_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn := &fakeConnection{banner: tc.banner, createErr: tc.createErr, readWrong: tc.wrong}
			r := DatabaseWork(context.Background(), conn, func() (bool, error) { return tc.pending, nil })
			if r.Status != tc.status || r.Code != tc.code {
				t.Fatalf("%+v", r)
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
