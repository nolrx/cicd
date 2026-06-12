// Package config loads runtime configuration from flags with environment-variable
// fallbacks.
package config

import (
	"flag"
	"os"
	"path/filepath"
	"strconv"
)

// Config holds all runtime knobs for the API server.
type Config struct {
	Addr     string // listen address, e.g. ":8080"
	DBPath   string // sqlite file path
	DataDir  string // root holding fixtures/ and runtime/
	Prod     bool   // serve the embedded SPA + stricter logging
	Workers  int    // job engine worker count
	Frontend string // dev-mode SPA origin allowed for CORS, e.g. http://localhost:5173

	// DevAuth trusts the X-Role header as the identity (no login). Tests and
	// local development only; must never be enabled in production.
	DevAuth bool
	// AdminPassword seeds the initial admin user when no users exist. If empty,
	// a random password is generated and printed once to stdout.
	AdminPassword string
	// PollInterval is the auto-update scheduler's git poll period in seconds.
	// 0 disables polling (webhooks still work).
	PollInterval int

	// MasterKey is the base64-encoded 32-byte at-rest encryption key. Required
	// in prod mode; in dev mode an absent key is generated into
	// {DataDir}/master.key (0600) at boot.
	MasterKey string
	// TLSCert/TLSKey enable HTTPS when both are set (ListenAndServeTLS).
	TLSCert string
	TLSKey  string
	// BuildTimeout caps one build-command run, in seconds (default 900).
	BuildTimeout int
	// BackupKeep is how many daily VACUUM INTO backups are retained under
	// {DataDir}/backup. 0 disables the daily backup loop.
	BackupKeep int
}

// Load parses flags (with CICD_* env fallbacks) and returns the resolved config.
func Load() Config {
	c := Config{
		Addr:          envStr("CICD_ADDR", ":8080"),
		DBPath:        envStr("CICD_DB", "data/cicd.db"),
		DataDir:       envStr("CICD_DATA_DIR", "data"),
		Prod:          envBool("CICD_PROD", false),
		Workers:       envInt("CICD_WORKERS", 4),
		Frontend:      envStr("CICD_FRONTEND_ORIGIN", "http://localhost:5173"),
		DevAuth:       envBool("CICD_DEV_AUTH", false),
		AdminPassword: envStr("CICD_ADMIN_PASSWORD", ""),
		PollInterval:  envInt("CICD_POLL_INTERVAL", 60),
		MasterKey:     envStr("CICD_MASTER_KEY", ""),
		TLSCert:       envStr("CICD_TLS_CERT", ""),
		TLSKey:        envStr("CICD_TLS_KEY", ""),
		BuildTimeout:  envInt("CICD_BUILD_TIMEOUT", 900),
		BackupKeep:    envInt("CICD_BACKUP_KEEP", 7),
	}
	flag.StringVar(&c.Addr, "addr", c.Addr, "listen address")
	flag.StringVar(&c.DBPath, "db", c.DBPath, "sqlite database path")
	flag.StringVar(&c.DataDir, "data", c.DataDir, "data directory (fixtures + runtime)")
	flag.BoolVar(&c.Prod, "prod", c.Prod, "production mode (serve embedded SPA)")
	flag.IntVar(&c.Workers, "workers", c.Workers, "job engine worker count")
	flag.StringVar(&c.Frontend, "frontend", c.Frontend, "dev SPA origin allowed for CORS")
	flag.BoolVar(&c.DevAuth, "dev-auth", c.DevAuth, "trust X-Role header (dev/test only)")
	flag.IntVar(&c.PollInterval, "poll-interval", c.PollInterval, "auto-update git poll seconds (0=off)")
	flag.StringVar(&c.TLSCert, "tls-cert", c.TLSCert, "TLS certificate file (with -tls-key enables HTTPS)")
	flag.StringVar(&c.TLSKey, "tls-key", c.TLSKey, "TLS private key file")
	flag.IntVar(&c.BuildTimeout, "build-timeout", c.BuildTimeout, "build command timeout seconds")
	flag.IntVar(&c.BackupKeep, "backup-keep", c.BackupKeep, "daily db backups to retain (0=off)")
	flag.Parse()
	if c.Prod && c.DevAuth {
		panic("CICD_DEV_AUTH must not be enabled together with CICD_PROD")
	}
	if c.Prod && c.MasterKey == "" {
		panic("CICD_MASTER_KEY is required in production mode (base64-encoded 32 bytes)")
	}
	return c
}

// TLSEnabled reports whether HTTPS serving is configured.
func (c Config) TLSEnabled() bool { return c.TLSCert != "" && c.TLSKey != "" }

// RuntimeDir is the root under which per-server resource directories live.
func (c Config) RuntimeDir() string { return filepath.Join(c.DataDir, "runtime") }

// FixturesDir is the root holding scannable fixture repositories.
func (c Config) FixturesDir() string { return filepath.Join(c.DataDir, "fixtures") }

func envStr(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	if v, ok := os.LookupEnv(key); ok {
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return def
}

func envInt(key string, def int) int {
	if v, ok := os.LookupEnv(key); ok {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}
