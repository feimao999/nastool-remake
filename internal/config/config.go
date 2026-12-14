package config

import (
	"os"
	"strings"
)

// Config holds runtime configuration loaded from environment variables.
type Config struct {
	Port              string
	DataDir           string
	DisableLocalLogin bool
	Version           string
}

// Version can be overridden at build time via -ldflags "-X .../config.Version=...".
var Version = "0.1.0-dev"

// Load reads environment variables with sensible defaults for local and Docker runs.
func Load() Config {
	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "3000"
	}

	dataDir := strings.TrimSpace(os.Getenv("DATA_DIR"))
	if dataDir == "" {
		dataDir = "./config"
	}

	return Config{
		Port:              port,
		DataDir:           dataDir,
		DisableLocalLogin: parseBool(os.Getenv("DISABLE_LOCAL_LOGIN")),
		Version:           Version,
	}
}

func parseBool(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
