// Package server serves liveness, the stored report and the double's small page.
package server

import (
	"encoding/json"
	"net/http"
	"os"
	"time"

	"github.com/deploydoubles/go-postgres/internal/config"
	"github.com/deploydoubles/go-postgres/internal/release"
	"github.com/deploydoubles/go-postgres/internal/report"
)

func Handler(c config.Config, commit string, started time.Time) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if release.Failure(os.Getenv("DOUBLE_FAIL"), "boot", commit) {
			http.Error(w, "deliberate boot failure", http.StatusServiceUnavailable)
			return
		}
		if release.Failure(os.Getenv("DOUBLE_FAIL"), "slow-boot", commit) {
			if delay := time.Until(started.Add(20 * time.Second)); delay > 0 {
				timer := time.NewTimer(delay)
				defer timer.Stop()
				select {
				case <-r.Context().Done():
					return
				case <-timer.C:
				}
			}
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		switch r.URL.Path {
		case "/.well-known/deploy-report":
			full := report.Read(c, commit, time.Now().Unix())
			out := report.ApplyTier(full, report.Tier(c, r.Header.Get("Authorization")), c.RunID, r.Header.Get("Deploy-Run-Id"))
			w.Header().Set("Content-Type", "application/health+json")
			if out.Status == "fail" {
				w.WriteHeader(http.StatusServiceUnavailable)
			}
			if r.Method != http.MethodHead {
				_ = json.NewEncoder(w).Encode(out)
			}
		case "/up":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte("ok\n"))
		case "/":
			if release.Failure(os.Getenv("DOUBLE_FAIL"), "500", commit) {
				http.Error(w, "deliberate request failure", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<!doctype html><html lang=\"en\"><meta charset=\"utf-8\"><title>go-postgres</title><h1>go-postgres</h1><p>A deploy double in Go with Postgres.</p><p><a href=\"/.well-known/deploy-report\">Deploy report</a></p></html>\n"))
		default:
			http.NotFound(w, r)
		}
	})
}
