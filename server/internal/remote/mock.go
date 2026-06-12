package remote

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"igame.github.com/cicd/server/internal/store"
)

// MockDialer reproduces the simulated connectivity behavior driven by
// Server.MockOutcome / MockLatencyMs. Used for driver="mock" servers (demo
// data) and in tests.
type MockDialer struct {
	// LatencyCap bounds the simulated delay so requests never hang too long.
	LatencyCap time.Duration
}

// NewMockDialer returns a mock dialer with the default 1.5s latency cap.
func NewMockDialer() *MockDialer { return &MockDialer{LatencyCap: 1500 * time.Millisecond} }

// Dial simulates connecting: sleeps MockLatencyMs then fails according to
// MockOutcome, or returns a mockConn that "executes" everything successfully.
func (d *MockDialer) Dial(ctx context.Context, srv *store.Server, _ *store.SSHKey) (Conn, error) {
	delay := time.Duration(srv.MockLatencyMs) * time.Millisecond
	if d.LatencyCap > 0 && delay > d.LatencyCap {
		delay = d.LatencyCap
	}
	select {
	case <-time.After(delay):
	case <-ctx.Done():
		return nil, ErrTimeout
	}
	switch srv.MockOutcome {
	case "timeout":
		return nil, ErrTimeout
	case "refused":
		return nil, ErrRefused
	case "auth_failed":
		return nil, ErrAuthFailed
	}
	return &mockConn{latency: delay}, nil
}

type mockConn struct {
	latency time.Duration
}

func (c *mockConn) Run(_ context.Context, cmd string, opts RunOpts) (Result, error) {
	out := fmt.Sprintf("(mock) $ %s\nok", cmd)
	if opts.OnLine != nil {
		for _, line := range strings.Split(out, "\n") {
			opts.OnLine("stdout", line)
		}
	}
	return Result{ExitCode: 0, Stdout: out, Latency: c.latency}, nil
}

func (c *mockConn) Upload(context.Context, string, string) error { return nil }

func (c *mockConn) Shell(context.Context, PtyConfig) (io.ReadWriteCloser, error) {
	return nil, fmt.Errorf("mock 服务器不支持交互式终端（使用沙箱终端）")
}

func (c *mockConn) Close() error { return nil }
