// Package config loads the server settings from environment variables.
package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Config holds every runtime setting of the server.
type Config struct {
	Addr               string
	DataDir            string
	PublicURL          string
	Password           string
	MCPToken           string
	AllowedUploadRoots []string
	AllowPrivateFetch  bool
	MaxBodyBytes       int64
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

// Load reads the environment and fills in defaults.
func Load() Config {
	c := Config{
		Addr:              env("DEV_ASSISTANT_ADDR", "0.0.0.0:3100"),
		DataDir:           env("DEV_ASSISTANT_DATA_DIR", "./data"),
		PublicURL:         strings.TrimRight(strings.TrimSpace(os.Getenv("DEV_ASSISTANT_PUBLIC_URL")), "/"),
		Password:          os.Getenv("DEV_ASSISTANT_PASSWORD"),
		MCPToken:          strings.TrimSpace(os.Getenv("DEV_ASSISTANT_MCP_TOKEN")),
		AllowPrivateFetch: os.Getenv("DEV_ASSISTANT_ALLOW_PRIVATE_FETCH") == "1",
		MaxBodyBytes:      64 << 20,
	}
	if v, err := strconv.ParseInt(env("DEV_ASSISTANT_MAX_BODY_MB", "64"), 10, 64); err == nil && v > 0 && v <= 1024 {
		c.MaxBodyBytes = v << 20
	}
	if abs, err := filepath.Abs(c.DataDir); err == nil {
		c.DataDir = abs
	}
	for _, r := range strings.Split(env("DEV_ASSISTANT_ALLOWED_UPLOAD_ROOTS", "/root/dev-assistant"), string(os.PathListSeparator)) {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		if abs, err := filepath.Abs(r); err == nil {
			r = abs
		}
		c.AllowedUploadRoots = append(c.AllowedUploadRoots, filepath.Clean(r))
	}
	return c
}

// DBPath is the SQLite database file.
func (c Config) DBPath() string { return filepath.Join(c.DataDir, "dev-assistant.db") }

// ArtifactsDir is the root of the extracted artifact files.
func (c Config) ArtifactsDir() string { return filepath.Join(c.DataDir, "artifacts") }

// CredentialsPath is where first-boot secrets are written.
func (c Config) CredentialsPath() string { return filepath.Join(c.DataDir, "credentials.json") }
