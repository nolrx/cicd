// Package configfile scans a server's runtime directory for yaml/env config
// files and versions their content. Secret detection is delegated to the secret
// package; diffing is done client-side from the (masked) version contents.
package configfile

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"context"

	"igame.github.com/cicd/server/internal/secret"
	"igame.github.com/cicd/server/internal/store"
)

// Scanner discovers and versions config files under per-server runtime dirs.
type Scanner struct {
	store      *store.Store
	runtimeDir string
}

// New returns a config scanner.
func New(st *store.Store, runtimeDir string) *Scanner {
	return &Scanner{store: st, runtimeDir: runtimeDir}
}

// Scan walks the server's runtime directory, registering each *.yaml/*.yml/*.env
// file and creating a new version when its on-disk content differs from the
// latest stored version. Returns the resulting config-file list.
func (s *Scanner) Scan(ctx context.Context, serverID string) ([]store.ConfigFile, error) {
	root := filepath.Join(s.runtimeDir, "servers", serverID)
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // tolerate unreadable entries
		}
		if d.IsDir() {
			return nil
		}
		format, ok := formatFor(d.Name())
		if !ok {
			return nil
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		content, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil
		}
		s.register(ctx, serverID, rel, format, string(content))
		return nil
	})
	return s.store.ListConfigFiles(ctx, serverID)
}

func (s *Scanner) register(ctx context.Context, serverID, rel, format, content string) {
	cf, err := s.store.UpsertConfigFile(ctx, serverID, rel, format)
	if err != nil {
		return
	}
	cur, err := s.store.GetCurrentConfigVersion(ctx, cf.ID)
	if err == nil && cur.Content == content {
		return // unchanged, no new version
	}
	paths := secret.Detect(content, format)
	_, _ = s.store.CreateConfigVersion(ctx, &store.ConfigVersion{
		ConfigFileID: cf.ID,
		Content:      content,
		SecretPaths:  store.StringSlice(paths),
		AuthorRole:   "system",
		Comment:      "imported by scan",
	})
}

func formatFor(name string) (string, bool) {
	switch {
	case strings.HasSuffix(name, ".env"):
		return "env", true
	case strings.HasSuffix(name, ".yaml"), strings.HasSuffix(name, ".yml"):
		return "yaml", true
	default:
		return "", false
	}
}
