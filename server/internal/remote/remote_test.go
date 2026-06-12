package remote

import (
	"context"
	"errors"
	"testing"
	"time"

	"igame.github.com/cicd/server/internal/store"
)

func TestMockDialerOutcomes(t *testing.T) {
	d := NewMockDialer()
	d.LatencyCap = 10 * time.Millisecond
	ctx := context.Background()

	cases := []struct {
		outcome string
		wantErr error
	}{
		{"success", nil},
		{"timeout", ErrTimeout},
		{"refused", ErrRefused},
		{"auth_failed", ErrAuthFailed},
	}
	for _, c := range cases {
		srv := &store.Server{ID: "srv_x", MockOutcome: c.outcome, MockLatencyMs: 1}
		conn, err := d.Dial(ctx, srv, nil)
		if c.wantErr == nil {
			if err != nil {
				t.Fatalf("%s: unexpected error %v", c.outcome, err)
			}
			res, err := conn.Run(ctx, "echo hi", RunOpts{})
			if err != nil || res.ExitCode != 0 {
				t.Fatalf("%s: run failed: %v %d", c.outcome, err, res.ExitCode)
			}
		} else if !errors.Is(err, c.wantErr) {
			t.Fatalf("%s: want %v, got %v", c.outcome, c.wantErr, err)
		}
	}
}

func TestStatusForMapsErrors(t *testing.T) {
	cases := []struct {
		err    error
		status string
		msg    string
	}{
		{nil, "online", ""},
		{ErrTimeout, "error", "SSH timeout"},
		{ErrRefused, "error", "connection refused"},
		{ErrAuthFailed, "error", "authentication failed"},
	}
	for _, c := range cases {
		status, msg := StatusFor(c.err)
		if status != c.status || msg != c.msg {
			t.Fatalf("StatusFor(%v) = %q,%q; want %q,%q", c.err, status, msg, c.status, c.msg)
		}
	}
}

func TestRouterPicksDriverByServer(t *testing.T) {
	r := &Router{Mock: NewMockDialer(), SSH: failDialer{}}
	ctx := context.Background()

	// mock driver goes to the mock dialer
	mockSrv := &store.Server{ID: "m", Driver: "mock", MockOutcome: "success"}
	if _, err := r.Dial(ctx, mockSrv, nil); err != nil {
		t.Fatalf("mock driver: %v", err)
	}
	// empty driver defaults to mock
	if _, err := r.Dial(ctx, &store.Server{ID: "e", MockOutcome: "success"}, nil); err != nil {
		t.Fatalf("default driver: %v", err)
	}
	// ssh driver goes to the ssh dialer
	if _, err := r.Dial(ctx, &store.Server{ID: "s", Driver: "ssh"}, nil); !errors.Is(err, errFailDialer) {
		t.Fatalf("ssh driver not routed: %v", err)
	}
}

var errFailDialer = errors.New("ssh dialer invoked")

type failDialer struct{}

func (failDialer) Dial(context.Context, *store.Server, *store.SSHKey) (Conn, error) {
	return nil, errFailDialer
}
