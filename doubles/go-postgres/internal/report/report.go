// Package report reads stored results and encodes the two report tiers.
package report

import (
	"crypto/sha256"
	"crypto/subtle"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/deploydoubles/go-postgres/internal/checks"
	"github.com/deploydoubles/go-postgres/internal/config"
	"github.com/deploydoubles/go-postgres/internal/store"
)

type Report struct {
	Status string `json:"status"`
	Deploy Deploy `json:"deploy"`
}
type Deploy struct {
	SpecVersion string                   `json:"spec_version"`
	Tier        string                   `json:"tier"`
	Settled     bool                     `json:"settled"`
	Checks      map[string]checks.Result `json:"checks"`
	App         *App                     `json:"app,omitempty"`
	Release     *Release                 `json:"release,omitempty"`
}
type App struct {
	Name      string `json:"name,omitempty"`
	Framework string `json:"framework"`
	Runtime   string `json:"runtime"`
	Double    string `json:"double,omitempty"`
}
type Release struct {
	Commit     *string `json:"commit"`
	BootedAt   *string `json:"booted_at"`
	RunIDMatch *bool   `json:"run_id_match"`
}

func Read(c config.Config, commit string, now int64) Report {
	s := store.Store{Directory: c.StorePath()}
	key := store.Key(commit)
	var results Results
	var boot struct {
		At int64 `json:"at"`
	}
	s.Read("boot-"+key, &boot)
	out := map[string]checks.Result{}
	if !s.Read("results-"+key, &results) {
		at, err := s.Boot("boot-"+key, now)
		boot.At = at
		if err != nil {
			out["scheduler"] = checks.At(checks.Fail("report_store_unwritable"), now)
		} else if now-at > SchedulerGrace {
			out["scheduler"] = checks.At(checks.Fail("scheduler_not_running"), at)
		} else {
			for name := range c.Checks {
				out[name] = checks.At(checks.Pending(), now)
			}
		}
	} else if now-results.RanAt > StaleAfter {
		out["scheduler"] = checks.At(checks.Fail("scheduler_results_stale"), results.RanAt)
	} else {
		for name := range c.Checks {
			switch name {
			case "scheduler":
				out[name] = scheduler(s, key, now, results.RanAt)
			case "scheduler.release":
				out[name] = schedulerRelease(s, key, now)
			default:
				if result, ok := results.Checks[name]; ok {
					out[name] = result
				} else {
					out[name] = checks.At(checks.Pending(), now)
				}
			}
		}
	}
	status, settled := "pass", true
	for _, result := range out {
		if result.Status == "pending" {
			settled = false
		}
		if result.Status == "fail" {
			status = "fail"
		} else if status != "fail" && (result.Status == "warn" || result.Status == "pending") {
			status = "warn"
		}
	}
	var sha, booted *string
	if commit != "" {
		sha = &commit
	}
	if boot.At > 0 {
		stamp := time.Unix(boot.At, 0).UTC().Format(time.RFC3339)
		booted = &stamp
	}
	app := &App{Framework: "none", Runtime: "go"}
	if regexp.MustCompile(`^[A-Za-z0-9 ._-]{1,64}$`).MatchString(c.Name) {
		app.Name = c.Name
	}
	if regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`).MatchString(c.Double) {
		app.Double = c.Double
	}
	if version := regexp.MustCompile(`^go([0-9]+\.[0-9]+)`).FindStringSubmatch(runtime.Version()); version != nil {
		app.Runtime += " " + version[1]
	}
	return Report{Status: status, Deploy: Deploy{SpecVersion: "0.1", Tier: "full", Settled: settled, Checks: out, App: app, Release: &Release{Commit: sha, BootedAt: booted}}}
}

func scheduler(s store.Store, key string, now, ranAt int64) checks.Result {
	var beat Heartbeat
	if !s.Read("heartbeat-"+key, &beat) {
		return checks.At(checks.Fail("scheduler_not_running"), ranAt)
	}
	if now-beat.At > SchedulerGrace {
		return checks.At(checks.Fail("scheduler_not_running"), beat.At)
	}
	return checks.At(checks.Pass("a fresh heartbeat from this release is present"), beat.At)
}

func schedulerRelease(s store.Store, key string, now int64) checks.Result {
	var own Heartbeat
	if !s.Read("heartbeat-"+key, &own) {
		return checks.At(checks.Pending(), now)
	}
	undecided := false
	for _, name := range s.Names("heartbeat-") {
		if name == "heartbeat-"+key {
			continue
		}
		var other Heartbeat
		if !s.Read(name, &other) {
			continue
		}
		for _, minute := range own.Minutes {
			if minute == own.FirstMinute || minute == other.FirstMinute || !contains(other.Minutes, minute) {
				continue
			}
			started := own.StartedMinute != nil && minute == *own.StartedMinute || other.StartedMinute != nil && minute == *other.StartedMinute
			if !started {
				return checks.At(checks.Fail("scheduler_release_mismatch"), own.At)
			}
			if minute >= now/60 {
				undecided = true
			}
		}
	}
	if undecided {
		return checks.At(checks.Pending(), own.At)
	}
	return checks.At(checks.Pass("heartbeats in each minute come from one commit"), own.At)
}

func SafeEqual(a, b string) bool {
	left, right := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(left[:], right[:]) == 1
}

func Tier(c config.Config, authorization string) string {
	if c.Tier == "full" {
		return "full"
	}
	parts := strings.Fields(authorization)
	if len(c.Token) >= 32 && len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") && SafeEqual(c.Token, parts[1]) {
		return "full"
	}
	return "public"
}

func ApplyTier(full Report, tier, configuredID, presentedID string) Report {
	if tier == "full" {
		release := *full.Deploy.Release
		want, got := strings.TrimSpace(configuredID), strings.TrimSpace(presentedID)
		if want != "" && got != "" {
			match := SafeEqual(want, got)
			release.RunIDMatch = &match
		}
		full.Deploy.Release = &release
		return full
	}
	full.Deploy.Tier, full.Deploy.App, full.Deploy.Release = "public", nil, nil
	public := map[string]checks.Result{}
	for name, result := range full.Deploy.Checks {
		public[name] = checks.Result{Status: result.Status}
	}
	full.Deploy.Checks = public
	return full
}
