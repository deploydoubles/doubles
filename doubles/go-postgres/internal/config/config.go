// Package config reads committed report settings. Only credentials and the run ID
// come from the environment; an environment variable cannot enable the full tier.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
)

var envName = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

type Declaration struct {
	Expected string   `json:"expected"`
	Required []string `json:"required"`
}

type Config struct {
	Tier            string                 `json:"tier"`
	Name            string                 `json:"name"`
	Double          string                 `json:"double"`
	Checks          map[string]Declaration `json:"checks"`
	StoreDirectory  string                 `json:"store_path"`
	MarkerDirectory string                 `json:"storage_marker_path"`
	Root            string                 `json:"-"`
	Token           string                 `json:"-"`
	RunID           string                 `json:"-"`
}

func Load(root string) Config {
	c := Config{Checks: map[string]Declaration{
		"database": {Expected: "postgres"}, "scheduler": {}, "scheduler.release": {},
		"storage": {}, "env": {Required: []string{"APP_ENV"}},
	}}
	if b, err := os.ReadFile(filepath.Join(root, "deploy-report.config.json")); err == nil {
		var file Config
		if json.Unmarshal(b, &file) == nil {
			c.Tier, c.Name, c.Double = file.Tier, file.Name, file.Double
			c.StoreDirectory, c.MarkerDirectory = file.StoreDirectory, file.MarkerDirectory
			for name, declaration := range file.Checks {
				if _, known := c.Checks[name]; known {
					if name == "env" {
						valid := []string{}
						for _, required := range declaration.Required {
							if ValidEnvName(required) {
								valid = append(valid, required)
							}
						}
						declaration.Required = valid
					}
					c.Checks[name] = declaration
				}
			}
		}
	}
	c.Root, c.Token, c.RunID = root, os.Getenv("DEPLOY_REPORT_TOKEN"), os.Getenv("DEPLOY_RUN_ID")
	return c
}

func (c Config) StorePath() string { return path(c.Root, c.StoreDirectory, "storage/deploy-report") }
func (c Config) MarkerPath() string {
	return path(c.Root, c.MarkerDirectory, "storage/app/deploy-report")
}

func path(root, committed, fallback string) string {
	if committed == "" {
		committed = fallback
	}
	if filepath.IsAbs(committed) {
		return committed
	}
	return filepath.Join(root, committed)
}

func ValidEnvName(name string) bool { return envName.MatchString(name) }
