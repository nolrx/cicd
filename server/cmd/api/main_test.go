package main

import (
	"context"
	"path/filepath"
	"testing"

	"igame.github.com/cicd/server/internal/auth"
	"igame.github.com/cicd/server/internal/config"
	"igame.github.com/cicd/server/internal/store"
)

func TestBootstrapAdmin(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	if err := st.Migrate(); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	ctx := context.Background()

	// creates admin from CICD_ADMIN_PASSWORD
	cfg := config.Config{AdminPassword: "boot-pass-123"}
	if err := bootstrapAdmin(ctx, st, cfg); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	u, err := st.GetUserByUsername(ctx, "admin")
	if err != nil {
		t.Fatalf("admin missing: %v", err)
	}
	if u.Role != "admin" || !u.IsActive {
		t.Fatalf("admin fields wrong: %+v", u)
	}
	if !auth.VerifyPassword(u.PasswordHash, "boot-pass-123") {
		t.Fatal("password not set from env")
	}

	// second run is a no-op (does not reset the password)
	cfg.AdminPassword = "different-pass"
	if err := bootstrapAdmin(ctx, st, cfg); err != nil {
		t.Fatalf("re-bootstrap: %v", err)
	}
	u2, _ := st.GetUserByUsername(ctx, "admin")
	if !auth.VerifyPassword(u2.PasswordHash, "boot-pass-123") {
		t.Fatal("bootstrap overwrote existing admin")
	}
	if n, _ := st.CountUsers(ctx); n != 1 {
		t.Fatalf("want 1 user, got %d", n)
	}
}
