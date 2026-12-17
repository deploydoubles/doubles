package server

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/deploydoubles/go-postgres/internal/config"
)

func TestHTTPAndPublicSecurity(t *testing.T) {
	c := config.Load(t.TempDir())
	c.Token, c.RunID = strings.Repeat("t", 32), "private-run"
	h := Handler(c, strings.Repeat("a", 40), time.Now())
	request := func(path, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("Deploy-Run-Id", c.RunID)
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		return res
	}
	res := request("/.well-known/deploy-report?token="+c.Token, "")
	if res.Code != 200 || res.Header().Get("Content-Type") != "application/health+json" || res.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(res)
	}
	if strings.Contains(res.Body.String(), "release") && strings.Contains(res.Body.String(), "run_id_match") {
		t.Fatal(res.Body.String())
	}
	res = request("/.well-known/deploy-report", c.Token)
	if !strings.Contains(res.Body.String(), `"run_id_match":true`) || strings.Contains(res.Body.String(), c.RunID) {
		t.Fatal(res.Body.String())
	}
	// A request only creates the boot marker; it never creates results or heartbeats.
	files, _ := os.ReadDir(c.StorePath())
	if len(files) != 1 || !strings.HasPrefix(files[0].Name(), "boot-") {
		t.Fatal(files)
	}
	if request("/up", "").Code != 200 || request("/", "").Code != 200 || request("/missing", "").Code != 404 {
		t.Fatal("routing")
	}
	if err := os.RemoveAll(c.StorePath()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.Root, "storage", "deploy-report"), []byte("file"), 0600); err != nil {
		t.Fatal(err)
	}
	if request("/.well-known/deploy-report", c.Token).Code != 503 || request("/up", "").Code != 200 {
		t.Fatal("failing report must not fail liveness")
	}
}

func TestFailureModes(t *testing.T) {
	c := config.Load(t.TempDir())
	commit := strings.Repeat("a", 40)
	for _, mode := range []string{"boot", "500", "slow-boot"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("DOUBLE_FAIL", mode+"@"+commit)
			h := Handler(c, commit, time.Now().Add(-21*time.Second))
			for _, path := range []string{"/", "/up", "/.well-known/deploy-report"} {
				res := httptest.NewRecorder()
				h.ServeHTTP(res, httptest.NewRequest("GET", path, nil))
				want := 200
				if mode == "boot" {
					want = 503
				} else if mode == "500" && path == "/" {
					want = 500
				}
				if res.Code != want {
					t.Fatalf("%s: got %d want %d", path, res.Code, want)
				}
			}
		})
	}
}
