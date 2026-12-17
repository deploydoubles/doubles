package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOnlyCommittedConfigEnablesFullTier(t *testing.T) {
	root := t.TempDir()
	t.Setenv("DEPLOY_REPORT_TIER", "full")
	t.Setenv("APP_NAME", "untrusted")
	if c := Load(root); c.Tier == "full" || c.Name != "" {
		t.Fatal(c)
	}
	file := `{"tier":"full","name":"go-postgres","checks":{"env":{"required":["APP_ENV","invalid name"]}},"store_path":"storage/results"}`
	if os.WriteFile(filepath.Join(root, "deploy-report.config.json"), []byte(file), 0600) != nil {
		t.Fatal("write failed")
	}
	c := Load(root)
	if c.Tier != "full" || c.Name != "go-postgres" || c.StorePath() != filepath.Join(root, "storage", "results") {
		t.Fatal(c)
	}
	if len(c.Checks["env"].Required) != 1 || c.Checks["env"].Required[0] != "APP_ENV" {
		t.Fatal(c.Checks)
	}
}
