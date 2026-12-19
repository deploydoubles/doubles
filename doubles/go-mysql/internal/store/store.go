// Package store owns the shared persistent JSON result store.
package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

var ErrStore = errors.New("report store unavailable")
var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

type Store struct{ Directory string }

func Key(commit string) string {
	if commit == "" {
		return "unknown"
	}
	return commit
}

func (s Store) path(name string) string {
	if !namePattern.MatchString(name) {
		panic("invalid report store name")
	}
	return filepath.Join(s.Directory, name+".json")
}

func (s Store) Read(name string, value any) bool {
	b, err := os.ReadFile(s.path(name))
	return err == nil && json.Unmarshal(b, value) == nil
}

func (s Store) temporary(value any) (string, error) {
	if os.MkdirAll(s.Directory, 0775) != nil {
		return "", ErrStore
	}
	b, err := json.Marshal(value)
	if err != nil {
		return "", ErrStore
	}
	f, err := os.CreateTemp(s.Directory, ".report-*.tmp")
	if err != nil {
		return "", ErrStore
	}
	name := f.Name()
	_, writeErr := f.Write(b)
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		os.Remove(name)
		return "", ErrStore
	}
	return name, nil
}

func (s Store) Write(name string, value any) error {
	temp, err := s.temporary(value)
	if err != nil {
		return err
	}
	defer os.Remove(temp)
	if os.Rename(temp, s.path(name)) != nil {
		return ErrStore
	}
	return nil
}

// Boot uses a hard link to publish a complete marker only if absent. Concurrent
// readers never see a partial marker, and the first writer wins.
func (s Store) Boot(name string, at int64) (int64, error) {
	var marker struct {
		At int64 `json:"at"`
	}
	if s.Read(name, &marker) && marker.At > 0 {
		return marker.At, nil
	}
	temp, err := s.temporary(map[string]int64{"at": at})
	if err != nil {
		return 0, err
	}
	defer os.Remove(temp)
	if err := os.Link(temp, s.path(name)); err != nil && !os.IsExist(err) {
		return 0, ErrStore
	}
	if !s.Read(name, &marker) || marker.At <= 0 {
		return 0, ErrStore
	}
	return marker.At, nil
}

func (s Store) Delete(name string) { _ = os.Remove(s.path(name)) }

func (s Store) Names(prefix string) []string {
	entries, _ := os.ReadDir(s.Directory)
	var out []string
	for _, entry := range entries {
		name := strings.TrimSuffix(entry.Name(), ".json")
		if strings.HasPrefix(name, prefix) && strings.HasSuffix(entry.Name(), ".json") && namePattern.MatchString(name) {
			out = append(out, name)
		}
	}
	return out
}

// Lock serializes scheduled runs, including separate cron invocations. The OS
// releases the advisory lock when a worker exits, even after a crash.
func (s Store) Lock() (func(), error) {
	if os.MkdirAll(s.Directory, 0775) != nil {
		return nil, ErrStore
	}
	f, err := os.OpenFile(filepath.Join(s.Directory, ".runner.lock"), os.O_CREATE|os.O_RDWR, 0664)
	if err != nil {
		return nil, ErrStore
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX) != nil {
		f.Close()
		return nil, ErrStore
	}
	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); _ = f.Close() }, nil
}
