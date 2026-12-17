package report

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/deploydoubles/go-postgres/internal/checks"
	"github.com/deploydoubles/go-postgres/internal/config"
	"github.com/deploydoubles/go-postgres/internal/store"
)

const testCommit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
const otherCommit = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

func setup(t *testing.T) (config.Config, store.Store, Runner) {
	t.Helper()
	c := config.Load(t.TempDir())
	c.Name, c.Double = "go-postgres", "go-postgres"
	s := store.Store{Directory: c.StorePath()}
	r := Runner{Config: c, Commit: testCommit, Check: func(context.Context, config.Config, string) map[string]checks.Result {
		return map[string]checks.Result{"database": checks.Pass("ok"), "env": checks.Pass("ok"), "storage": checks.Pass("ok")}
	}}
	return c, s, r
}
func run(t *testing.T, r Runner, now int64, boot bool) {
	t.Helper()
	if err := r.Once(context.Background(), now, boot); err != nil {
		t.Fatal(err)
	}
}

func TestGraceStalenessAndEvidence(t *testing.T) {
	c, s, r := setup(t)
	initial := Read(c, testCommit, 600)
	if initial.Status != "warn" || initial.Deploy.Settled || len(initial.Deploy.Checks) != 5 {
		t.Fatal(initial)
	}
	if Read(c, testCommit, 720).Status != "warn" {
		t.Fatal("grace boundary")
	}
	dead := Read(c, testCommit, 721)
	if len(dead.Deploy.Checks) != 1 || dead.Deploy.Checks["scheduler"].Code != "scheduler_not_running" {
		t.Fatal(dead)
	}
	run(t, r, 780, true)
	full := Read(c, testCommit, 800)
	if full.Status != "pass" || !full.Deploy.Settled {
		t.Fatal(full)
	}
	if full.Deploy.Checks["database"].CheckedAt != checks.At(checks.Pass(""), 780).CheckedAt {
		t.Fatal("request refreshed evidence")
	}
	if Read(c, testCommit, 901).Deploy.Checks["scheduler"].Code != "scheduler_not_running" {
		t.Fatal("heartbeat bound")
	}
	stale := Read(c, testCommit, 961)
	if len(stale.Deploy.Checks) != 1 || stale.Deploy.Checks["scheduler"].Code != "scheduler_results_stale" {
		t.Fatal(stale)
	}
	var boot struct {
		At int64 `json:"at"`
	}
	s.Read("boot-"+testCommit, &boot)
	if boot.At != 600 {
		t.Fatal("report rewrote boot marker")
	}
}

func TestUnwritableStoreFails(t *testing.T) {
	c, _, _ := setup(t)
	if err := os.WriteFile(filepath.Join(c.Root, "storage"), []byte("file"), 0600); err != nil {
		t.Fatal(err)
	}
	r := Read(c, testCommit, 600)
	if len(r.Deploy.Checks) != 1 || r.Deploy.Checks["scheduler"].Code != "report_store_unwritable" {
		t.Fatal(r)
	}
}

func TestTiersEncodingAndRunID(t *testing.T) {
	c, _, r := setup(t)
	run(t, r, 600, true)
	full := Read(c, testCommit, 601)
	c.Token = strings.Repeat("t", 32)
	for header, expected := range map[string]string{"": "public", "Bearer wrong": "public", "Basic " + c.Token: "public", "bEaReR " + c.Token: "full"} {
		if Tier(c, header) != expected {
			t.Fatal(header)
		}
	}
	c.Token = "short"
	if Tier(c, "Bearer short") != "public" {
		t.Fatal("short token accepted")
	}
	c.Tier = "full"
	if Tier(c, "") != "full" {
		t.Fatal("committed opt-in ignored")
	}
	public := ApplyTier(full, "public", "secret-run", "secret-run")
	b, _ := json.Marshal(public)
	var encoded map[string]any
	json.Unmarshal(b, &encoded)
	deploy := encoded["deploy"].(map[string]any)
	if len(deploy) != 4 || deploy["app"] != nil || deploy["release"] != nil {
		t.Fatal(string(b))
	}
	for _, value := range deploy["checks"].(map[string]any) {
		if len(value.(map[string]any)) != 1 {
			t.Fatal(string(b))
		}
	}
	for _, pair := range [][2]string{{"", "x"}, {"x", ""}, {"x", "x"}, {"x", "y"}} {
		out := ApplyTier(full, "full", pair[0], pair[1])
		match := out.Deploy.Release.RunIDMatch
		if pair[0] == "" || pair[1] == "" {
			if match != nil {
				t.Fatal("missing ID")
			}
		} else if match == nil || *match != (pair[0] == pair[1]) {
			t.Fatal("ID mismatch")
		}
	}
	b, _ = json.Marshal(ApplyTier(full, "full", "secret-run", "secret-run"))
	if strings.Contains(string(b), "secret-run") {
		t.Fatal("run ID leaked")
	}
	if full.Deploy.Release.RunIDMatch != nil || full.Deploy.App == nil {
		t.Fatal("tier application mutated source")
	}
}

func TestConcurrentOnceDeduplicatesAndCronIsNotTakeover(t *testing.T) {
	c, s, r := setup(t)
	var calls atomic.Int32
	r.Check = func(context.Context, config.Config, string) map[string]checks.Result {
		calls.Add(1)
		return map[string]checks.Result{"database": checks.Pass("ok")}
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := r.Once(context.Background(), 600, false); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("%d runs in one minute", calls.Load())
	}
	var beat Heartbeat
	s.Read("heartbeat-"+testCommit, &beat)
	if beat.StartedMinute != nil {
		t.Fatal("cron became takeover")
	}
	run(t, r, 660, false)
	if calls.Load() != 2 {
		t.Fatal(calls.Load())
	}
	if Read(c, testCommit, 661).Deploy.Checks["scheduler"].Status != "pass" {
		t.Fatal("scheduler")
	}
}

func TestOverlapTakeoverAndRestartLoop(t *testing.T) {
	c, _, a := setup(t)
	b := a
	b.Commit = otherCommit
	run(t, a, 600, true)
	run(t, b, 660, true)
	run(t, a, 660, false)
	if Read(c, otherCommit, 661).Deploy.Checks["scheduler.release"].Status != "pass" {
		t.Fatal("first minute exempt")
	}
	run(t, a, 720, false)
	run(t, b, 720, false)
	if Read(c, otherCommit, 721).Deploy.Checks["scheduler.release"].Code != "scheduler_release_mismatch" {
		t.Fatal("overlap hidden")
	}

	c, _, a = setup(t)
	b = a
	b.Commit = otherCommit
	run(t, a, 600, true)
	run(t, b, 600, true)
	run(t, a, 660, true)
	run(t, b, 660, true)
	if Read(c, testCommit, 661).Deploy.Checks["scheduler.release"].Status != "pending" {
		t.Fatal("current restart minute must wait")
	}
	run(t, a, 720, true)
	run(t, b, 720, true)
	if Read(c, testCommit, 721).Deploy.Checks["scheduler.release"].Code != "scheduler_release_mismatch" {
		t.Fatal("restart loop hid earlier overlap")
	}
}

func TestReturningReleaseResetsEarlierLife(t *testing.T) {
	c, s, a := setup(t)
	b := a
	b.Commit = otherCommit
	run(t, a, 600, true)
	run(t, b, 660, true)
	run(t, a, 720, true)
	var boot struct {
		At int64 `json:"at"`
	}
	s.Read("boot-"+testCommit, &boot)
	var beat Heartbeat
	s.Read("heartbeat-"+testCommit, &beat)
	if boot.At != 720 || beat.FirstMinute != 12 || len(beat.Minutes) != 1 {
		t.Fatalf("%+v %+v", boot, beat)
	}
	if Read(c, testCommit, 721).Status != "pass" {
		t.Fatal("rollback failed")
	}
	run(t, a, 961, true)
	s.Read("boot-"+testCommit, &boot)
	if boot.At != 961 {
		t.Fatal("stale release boot not reset")
	}
	s.Delete("results-" + testCommit)
	run(t, a, 1020, true)
	s.Read("boot-"+testCommit, &boot)
	if boot.At != 1020 {
		t.Fatal("orphaned state boot not reset")
	}
}
