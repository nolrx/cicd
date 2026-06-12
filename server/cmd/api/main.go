// Command api is the CICD console backend: REST + WebSocket API over SQLite with
// a simulated-but-stateful job engine.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"igame.github.com/cicd/server/internal/api"
	"igame.github.com/cicd/server/internal/auth"
	"igame.github.com/cicd/server/internal/config"
	"igame.github.com/cicd/server/internal/engine"
	"igame.github.com/cicd/server/internal/scheduler"
	"igame.github.com/cicd/server/internal/secret"
	"igame.github.com/cicd/server/internal/store"
	"igame.github.com/cicd/server/internal/ws"
)

func main() {
	cfg := config.Load()
	if err := run(cfg); err != nil {
		log.Fatalf("fatal: %v", err)
	}
}

// bootstrapAdmin creates the initial admin user when the users table is empty.
// The password comes from CICD_ADMIN_PASSWORD, or is generated and printed once
// to stdout (never logged again). Skipped under DevAuth-only test setups that
// pre-create users.
func bootstrapAdmin(ctx context.Context, st *store.Store, cfg config.Config) error {
	n, err := st.CountUsers(ctx)
	if err != nil || n > 0 {
		return err
	}
	pw := cfg.AdminPassword
	generated := false
	if pw == "" {
		if pw, err = auth.RandomPassword(); err != nil {
			return err
		}
		generated = true
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	u := &store.User{Username: "admin", PasswordHash: hash, Role: "admin", IsActive: true}
	if err := st.CreateUser(ctx, u); err != nil {
		return err
	}
	if generated {
		fmt.Printf("\n=== 初始管理员账号已创建 ===\n  用户名: admin\n  密码:   %s\n  （仅显示这一次，请登录后立即修改）\n\n", pw)
	} else {
		log.Println("初始管理员账号 admin 已根据 CICD_ADMIN_PASSWORD 创建")
	}
	return nil
}

func run(cfg config.Config) error {
	// 1. ensure data directories exist.
	for _, d := range []string{cfg.DataDir, cfg.FixturesDir(), cfg.RuntimeDir(), filepath.Join(cfg.RuntimeDir(), "servers")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}

	// 2. write fixture repos (idempotent).
	if err := store.EnsureFixtures(cfg.FixturesDir()); err != nil {
		return err
	}

	// 3. open db, migrate, seed.
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.Migrate(); err != nil {
		return err
	}
	ctx := context.Background()

	// at-rest encryption: env key in prod, auto-generated key file in dev.
	keyB64 := cfg.MasterKey
	if keyB64 == "" {
		if keyB64, err = secret.LoadOrCreateKeyFile(filepath.Join(cfg.DataDir, "master.key")); err != nil {
			return fmt.Errorf("初始化 master key 失败: %w", err)
		}
		log.Printf("CICD_MASTER_KEY 未设置，使用 %s（仅限开发环境）", filepath.Join(cfg.DataDir, "master.key"))
	}
	cph, err := secret.NewCipher(keyB64)
	if err != nil {
		return err
	}
	st.SetCipher(cph)

	if err := st.Seed(ctx, cfg.RuntimeDir()); err != nil {
		return err
	}
	if err := bootstrapAdmin(ctx, st, cfg); err != nil {
		return err
	}
	// encrypt any plaintext secrets left over from before encryption existed.
	if n, err := st.EncryptExistingSecrets(ctx); err != nil {
		return fmt.Errorf("存量密文迁移失败: %w", err)
	} else if n > 0 {
		log.Printf("已就地加密 %d 条存量敏感数据（SSH 私钥/配置内容）", n)
	}

	// 4. hub + engine + scheduler + api server.
	hub := ws.NewHub()
	eng := engine.New(st, hub, cfg.FixturesDir(), cfg.RuntimeDir(), cfg.Workers, 450*time.Millisecond)
	eng.Start(ctx)
	defer eng.Stop()

	if cfg.PollInterval > 0 {
		sched := scheduler.New(st, eng, time.Duration(cfg.PollInterval)*time.Second)
		sched.Start()
		defer sched.Stop()
	}

	apiServer := api.NewServer(st, cfg, hub, eng)

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           apiServer.Router(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		// WriteTimeout deliberately unset: WS streams and slow job-log tails are
		// long-lived; ReadHeaderTimeout + ws read deadlines bound the risk.
	}

	// 5. daily SQLite backup (VACUUM INTO), keeping the most recent N copies.
	backupQuit := make(chan struct{})
	if cfg.BackupKeep > 0 {
		go backupLoop(st, filepath.Join(cfg.DataDir, "backup"), cfg.BackupKeep, backupQuit)
	}
	defer close(backupQuit)

	// 6. graceful shutdown.
	errCh := make(chan error, 1)
	go func() {
		scheme := "http"
		if cfg.TLSEnabled() {
			scheme = "https"
		}
		log.Printf("listening on %s (%s, data=%s prod=%v)", cfg.Addr, scheme, cfg.DataDir, cfg.Prod)
		var err error
		if cfg.TLSEnabled() {
			err = srv.ListenAndServeTLS(cfg.TLSCert, cfg.TLSKey)
		} else {
			err = srv.ListenAndServe()
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-errCh:
		return err
	case <-stop:
		log.Println("shutting down...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}

// backupLoop writes a consistent snapshot (VACUUM INTO) once per day and prunes
// old copies beyond keep. The first backup runs shortly after boot so a fresh
// deployment is covered immediately.
func backupLoop(st *store.Store, dir string, keep int, quit <-chan struct{}) {
	timer := time.NewTimer(time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-quit:
			return
		case <-timer.C:
		}
		if err := st.BackupInto(context.Background(), dir, keep); err != nil {
			log.Printf("backup: %v", err)
		}
		timer.Reset(24 * time.Hour)
	}
}
