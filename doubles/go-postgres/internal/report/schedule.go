package report

import (
	"context"
	"time"

	"github.com/deploydoubles/go-postgres/internal/checks"
	"github.com/deploydoubles/go-postgres/internal/config"
	"github.com/deploydoubles/go-postgres/internal/store"
)

const StaleAfter int64 = 180
const SchedulerGrace int64 = 120

type Results struct {
	Since  int64                    `json:"since"`
	RanAt  int64                    `json:"ran_at"`
	Checks map[string]checks.Result `json:"checks"`
}

type Heartbeat struct {
	Commit        string  `json:"commit"`
	At            int64   `json:"at"`
	FirstMinute   int64   `json:"first_minute"`
	StartedMinute *int64  `json:"started_minute,omitempty"`
	Minutes       []int64 `json:"minutes"`
}

type Runner struct {
	Config config.Config
	Commit string
	// Check injection lets tests exercise time and shared-store behavior without a database.
	Check func(context.Context, config.Config, string) map[string]checks.Result
}

func (r Runner) Once(ctx context.Context, now int64, processStart bool) error {
	s := store.Store{Directory: r.Config.StorePath()}
	unlock, err := s.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	key := store.Key(r.Commit)
	var previous Results
	hasResults := s.Read("results-"+key, &previous)
	if returning(s, key, previous, hasResults, now) {
		s.Delete("heartbeat-" + key)
		s.Delete("boot-" + key)
		previous, hasResults = Results{}, false
	}
	if _, err := s.Boot("boot-"+key, now); err != nil {
		return err
	}
	var beat Heartbeat
	s.Read("heartbeat-"+key, &beat)
	minute := now / 60
	// A cron invocation and a daemon of this release share one minute's run.
	// Different releases keep separate evidence: suppressing their heartbeats
	// would hide an obsolete scheduler that the release check must detect.
	if hasResults && previous.RanAt/60 == minute && beat.At/60 == minute {
		if processStart {
			beat.StartedMinute = &minute
			return s.Write("heartbeat-"+key, beat)
		}
		return nil
	}
	work := r.Check
	if work == nil {
		work = checks.Run
	}
	results := work(ctx, r.Config, r.Commit)
	for name, result := range results {
		results[name] = checks.At(result, now)
	}
	since := previous.Since
	if !hasResults {
		since = now
	}
	if err := s.Write("results-"+key, Results{Since: since, RanAt: now, Checks: results}); err != nil {
		return err
	}
	if beat.At == 0 {
		beat.FirstMinute = minute
	}
	beat.Commit, beat.At = key, now
	if processStart {
		beat.StartedMinute = &minute
	}
	if !contains(beat.Minutes, minute) {
		beat.Minutes = append(beat.Minutes, minute)
	}
	if len(beat.Minutes) > 5 {
		beat.Minutes = beat.Minutes[len(beat.Minutes)-5:]
	}
	if err := s.Write("heartbeat-"+key, beat); err != nil {
		return err
	}
	prune(s, key, now)
	return nil
}

func returning(s store.Store, key string, previous Results, exists bool, now int64) bool {
	if exists {
		if now-previous.RanAt > StaleAfter {
			return true
		}
		if now-previous.RanAt > 90 {
			for _, name := range s.Names("results-") {
				var other Results
				if name != "results-"+key && s.Read(name, &other) && other.Since > previous.RanAt {
					return true
				}
			}
		}
		return false
	}
	var beat Heartbeat
	if s.Read("heartbeat-"+key, &beat) {
		return true
	}
	var boot struct {
		At int64 `json:"at"`
	}
	return s.Read("boot-"+key, &boot) && now-boot.At > StaleAfter
}

func prune(s store.Store, key string, now int64) {
	for _, prefix := range []string{"results-", "heartbeat-", "boot-"} {
		for _, name := range s.Names(prefix) {
			if name == prefix+key {
				continue
			}
			var data struct {
				At    int64 `json:"at"`
				RanAt int64 `json:"ran_at"`
			}
			valid := s.Read(name, &data)
			at := data.At
			if prefix == "results-" {
				at = data.RanAt
			}
			if !valid || now-at > 3600 {
				s.Delete(name)
			}
		}
	}
}

func contains(values []int64, value int64) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}

// Loop runs immediately, then at minute boundaries, never concurrently.
func (r Runner) Loop(ctx context.Context, onError func(error)) {
	first := true
	for {
		if err := r.Once(ctx, time.Now().Unix(), first); err != nil {
			onError(err)
		}
		first = false
		now := time.Now()
		timer := time.NewTimer(now.Truncate(time.Minute).Add(time.Minute).Sub(now))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
