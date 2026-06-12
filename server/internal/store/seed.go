package store

import (
	"context"
	"os"
	"path/filepath"
)

// EnsureFixtures writes the scannable fixture repositories to disk if they are
// absent. These are REAL files the scanner walks (the app never clones remotes).
func EnsureFixtures(fixturesDir string) error {
	files := map[string]string{
		// node project (package.json -> node, build from scripts.build)
		"shop-web/package.json": `{
  "name": "shop-web",
  "version": "1.4.2",
  "private": true,
  "scripts": {
    "build": "vite build",
    "start": "node server.js",
    "test": "vitest run"
  },
  "dependencies": { "react": "^18.2.0", "react-dom": "^18.2.0" }
}
`,
		"shop-web/src/index.ts": "export const name = 'shop-web';\nconsole.log('booting', name);\n",
		"shop-web/deploy.yaml": "service: shop-web\nreplicas: 3\nport: 8080\n",

		// go project (go.mod -> go; Dockerfile present but go wins by precedence)
		"billing-svc/go.mod":     "module github.com/acme/billing-svc\n\ngo 1.22\n",
		"billing-svc/main.go":    "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"billing-svc up\") }\n",
		"billing-svc/Dockerfile": "FROM golang:1.22 AS build\nWORKDIR /src\nCOPY . .\nRUN go build -o /bin/app ./...\n\nFROM gcr.io/distroless/base\nCOPY --from=build /bin/app /app\nENTRYPOINT [\"/app\"]\n",

		// docker-only project (Dockerfile -> docker)
		"edge-proxy/Dockerfile": "FROM nginx:1.27-alpine\nCOPY nginx.conf /etc/nginx/nginx.conf\nEXPOSE 80\n",
		"edge-proxy/nginx.conf": "events {}\nhttp {\n  server {\n    listen 80;\n    location / { proxy_pass http://shop-web:8080; }\n  }\n}\n",

		// generic config repo (yaml only -> generic)
		"infra-config/cluster.yaml": "cluster: prod-east\nnodes: 5\nregion: us-east-1\n",
		"infra-config/values.yml":   "ingress:\n  enabled: true\n  host: app.example.com\n",
	}
	for rel, content := range files {
		full := filepath.Join(fixturesDir, rel)
		if _, err := os.Stat(full); err == nil {
			continue // already present
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// sample config files dropped into a server's shared/config runtime dir so the
// config scanner + secret masking are demoable immediately.
const seedAppYAML = `app:
  name: shop-web
  port: 8080
  log_level: info
database:
  host: db.internal
  port: 5432
  user: shop
  password: s3cr3t-pg-pass
cache:
  redis_url: redis://cache.internal:6379
`

const seedDatabaseEnv = `DB_HOST=db.internal
DB_PORT=5432
DB_USER=shop
DB_PASSWORD=p@ssw0rd-123
API_TOKEN=tok_live_abc123def456
LOG_LEVEL=info
`

// Seed populates the database with demo-ready data exactly once (guarded by the
// "seeded" app setting). It also writes the sample runtime config files.
func (s *Store) Seed(ctx context.Context, runtimeDir string) error {
	if v, _ := s.GetSetting(ctx, "seeded"); v == "1" {
		return nil
	}

	// --- ssh keys --------------------------------------------------------
	deployKey := &SSHKey{
		Name:        "deploy-bot",
		Fingerprint: "SHA256:1dQ8XBlbcpUFTSAGwsLnYxRbmFFJSDpiWdpkgJ2PV5g",
		PublicKey:   "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDemoSeedKeyDeployBot0000000000000000000 deploy-bot@cicd",
		PrivateKey: "-----BEGIN OPENSSH PRIVATE KEY-----\n" +
			"b3BlbnNzaC1rZXktdjEAAAAABG5vbmUAAAAEbm9uZQAAAAAAAAABAAAAMwAAAAtzc2gtZW\n" +
			"QyNTUxOQAAACDemoSeedKeyMaterialNotARealKey0000000000000000000000000000\n" +
			"-----END OPENSSH PRIVATE KEY-----",
	}
	if err := s.CreateSSHKey(ctx, deployKey); err != nil {
		return err
	}

	// --- servers -------------------------------------------------------
	prod := &Server{Name: "prod-web-01", Host: "10.0.1.11", Port: 22, Environment: "prod",
		Tags: StringSlice{"web", "prod"}, MockOutcome: "success", MockLatencyMs: 500, SSHKeyID: deployKey.ID}
	if err := s.CreateServer(ctx, prod); err != nil {
		return err
	}
	staging := &Server{Name: "staging-api-02", Host: "10.0.2.22", Port: 22, Environment: "staging",
		Tags: StringSlice{"api", "staging"}, MockOutcome: "timeout", MockLatencyMs: 1200}
	if err := s.CreateServer(ctx, staging); err != nil {
		return err
	}
	dev := &Server{Name: "dev-box-03", Host: "127.0.0.1", Port: 22, Environment: "dev",
		Tags: StringSlice{"dev"}, MockOutcome: "success", MockLatencyMs: 200}
	if err := s.CreateServer(ctx, dev); err != nil {
		return err
	}

	// --- resource dirs for prod (some present, some missing for the demo) ---
	cfgDirAbs := filepath.Join(runtimeDir, "servers", prod.ID, "shared", "config")
	if err := os.MkdirAll(cfgDirAbs, 0o755); err != nil {
		return err
	}
	_ = writeIfAbsent(filepath.Join(cfgDirAbs, "app.yaml"), seedAppYAML)
	_ = writeIfAbsent(filepath.Join(cfgDirAbs, "database.env"), seedDatabaseEnv)

	dirs := []struct {
		rel, purpose, status string
	}{
		{"shared/config", "config", "present"},
		{"releases", "releases", "missing"},
		{"current", "current", "missing"},
		{"logs", "logs", "missing"},
	}
	for _, d := range dirs {
		rd := &ResourceDir{ServerID: prod.ID, RelPath: d.rel, Purpose: d.purpose, Status: d.status}
		if err := s.CreateResourceDir(ctx, rd); err != nil {
			return err
		}
	}

	// --- config files + initial versions ------------------------------
	appCfg, err := s.UpsertConfigFile(ctx, prod.ID, "shared/config/app.yaml", "yaml")
	if err != nil {
		return err
	}
	if _, err := s.CreateConfigVersion(ctx, &ConfigVersion{ConfigFileID: appCfg.ID, Content: seedAppYAML,
		SecretPaths: StringSlice{"database.password"}, AuthorRole: "admin", Comment: "initial import"}); err != nil {
		return err
	}
	envCfg, err := s.UpsertConfigFile(ctx, prod.ID, "shared/config/database.env", "env")
	if err != nil {
		return err
	}
	if _, err := s.CreateConfigVersion(ctx, &ConfigVersion{ConfigFileID: envCfg.ID, Content: seedDatabaseEnv,
		SecretPaths: StringSlice{"DB_PASSWORD", "API_TOKEN"}, AuthorRole: "admin", Comment: "initial import"}); err != nil {
		return err
	}

	// --- repos --------------------------------------------------------
	shop := &Repo{Name: "shop-web", URL: "git@github.com:acme/shop-web.git", FixturePath: "shop-web",
		DefaultBranch: "main", ProjectType: "unknown", ScanStatus: "idle"}
	if err := s.CreateRepo(ctx, shop); err != nil {
		return err
	}
	billing := &Repo{Name: "billing-svc", URL: "git@github.com:acme/billing-svc.git", FixturePath: "billing-svc",
		DefaultBranch: "main", ProjectType: "go", BuildCommand: "go build ./...", ScanStatus: "success"}
	if err := s.CreateRepo(ctx, billing); err != nil {
		return err
	}
	if err := s.CreateRepo(ctx, &Repo{Name: "edge-proxy", URL: "git@github.com:acme/edge-proxy.git",
		FixturePath: "edge-proxy", DefaultBranch: "main", ProjectType: "unknown", ScanStatus: "idle"}); err != nil {
		return err
	}
	if err := s.CreateRepo(ctx, &Repo{Name: "infra-config", URL: "git@github.com:acme/infra-config.git",
		FixturePath: "infra-config", DefaultBranch: "main", ProjectType: "unknown", ScanStatus: "idle"}); err != nil {
		return err
	}

	// billing-svc has prior successful releases so rollback is demoable.
	if _, err := s.RecordHistory(ctx, &ReleaseHistory{RepoID: billing.ID, ServerID: prod.ID,
		Version: "v1.1.0", CommitSHA: "a1b2c3d", Note: "release v1.1.0"}); err != nil {
		return err
	}
	if _, err := s.RecordHistory(ctx, &ReleaseHistory{RepoID: billing.ID, ServerID: prod.ID,
		Version: "v1.2.0", CommitSHA: "e4f5a6b", Note: "release v1.2.0"}); err != nil {
		return err
	}

	// auto-update policy for shop-web (disabled, approval required).
	if err := s.UpsertPolicy(ctx, &AutoUpdatePolicy{RepoID: shop.ID, ServerID: prod.ID,
		IsEnabled: false, RequiresApproval: true, Branch: "main"}); err != nil {
		return err
	}

	// --- a few app logs -----------------------------------------------
	_, _ = s.InsertAppLog(ctx, "info", "system", "", "CICD console seeded")
	_, _ = s.InsertAppLog(ctx, "info", "scheduler", "", "auto-update watcher started")
	_, _ = s.InsertAppLog(ctx, "warn", "health", prod.ID, "prod-web-01 health check pending")

	return s.SetSetting(ctx, "seeded", "1")
}

func writeIfAbsent(path, content string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}
