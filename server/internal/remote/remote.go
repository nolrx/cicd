// Package remote abstracts command execution and file transfer against a target
// server. Two implementations exist: a real SSH/SFTP dialer and a mock dialer
// that reproduces the simulated outcomes (MockOutcome / MockLatencyMs) used by
// demo servers and tests. The engine, terminal, and connectivity test all go
// through this interface, so switching a server's driver flips every feature at
// once.
package remote

import (
	"context"
	"errors"
	"io"
	"time"

	"igame.github.com/cicd/server/internal/store"
)

// RunOpts controls one command execution.
type RunOpts struct {
	Timeout time.Duration
	// OnLine, when set, receives each output line as it is produced
	// (stream is "stdout" or "stderr"). Used to stream build/deploy logs live.
	OnLine func(stream, line string)
}

// Result is the outcome of a completed command.
type Result struct {
	ExitCode int
	Stdout   string
	Stderr   string
	Latency  time.Duration
}

// PtyConfig describes an interactive shell request.
type PtyConfig struct {
	Term string
	Cols int
	Rows int
}

// Resizer is optionally implemented by Shell streams that support live window
// resizing (the real SSH PTY does; mock shells don't).
type Resizer interface {
	Resize(cols, rows int) error
}

// Conn is a live connection to one server.
type Conn interface {
	// Run executes cmd and waits for completion. A non-zero exit code is NOT an
	// error (check Result.ExitCode); errors mean transport-level failure.
	Run(ctx context.Context, cmd string, opts RunOpts) (Result, error)
	// Upload copies a local file or directory tree to remotePath.
	Upload(ctx context.Context, localPath, remotePath string) error
	// Shell opens an interactive PTY shell (used by the web terminal).
	Shell(ctx context.Context, pty PtyConfig) (io.ReadWriteCloser, error)
	// Close releases the connection (pooled dialers may keep it alive).
	Close() error
}

// Dialer opens connections to servers.
type Dialer interface {
	Dial(ctx context.Context, srv *store.Server, key *store.SSHKey) (Conn, error)
}

// Classified connection errors, mapped to the server status enum by callers.
var (
	ErrTimeout     = errors.New("connection timed out")
	ErrRefused     = errors.New("connection refused")
	ErrAuthFailed  = errors.New("authentication failed")
	ErrHostKey     = errors.New("host key mismatch")
	ErrUnreachable = errors.New("host unreachable")
)

// StatusFor maps a dial error to the servers.status enum and a human message.
func StatusFor(err error) (status, msg string) {
	switch {
	case err == nil:
		return "online", ""
	case errors.Is(err, ErrTimeout):
		return "error", "SSH timeout"
	case errors.Is(err, ErrRefused):
		return "error", "connection refused"
	case errors.Is(err, ErrAuthFailed):
		return "error", "authentication failed"
	case errors.Is(err, ErrHostKey):
		return "error", "host key mismatch（主机指纹变化，需管理员重置）"
	default:
		return "error", err.Error()
	}
}
