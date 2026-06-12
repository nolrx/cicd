package remote

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"igame.github.com/cicd/server/internal/store"
)

// testSSHServer is a minimal in-process SSH server: accepts the given client
// public key and replies to every exec request with a fixed payload + exit 0.
func testSSHServer(t *testing.T, authorizedKey ssh.PublicKey) (addr string, hostPub ssh.PublicKey) {
	t.Helper()

	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostSigner, err := ssh.NewSignerFromKey(hostPriv)
	if err != nil {
		t.Fatal(err)
	}

	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if authorizedKey != nil && string(key.Marshal()) == string(authorizedKey.Marshal()) {
				return &ssh.Permissions{}, nil
			}
			return nil, fmt.Errorf("unknown key")
		},
	}
	cfg.AddHostKey(hostSigner)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go func(nc net.Conn) {
				sconn, chans, reqs, err := ssh.NewServerConn(nc, cfg)
				if err != nil {
					return
				}
				defer sconn.Close()
				go ssh.DiscardRequests(reqs)
				for newCh := range chans {
					if newCh.ChannelType() != "session" {
						_ = newCh.Reject(ssh.UnknownChannelType, "unsupported")
						continue
					}
					ch, chReqs, err := newCh.Accept()
					if err != nil {
						continue
					}
					go func(ch ssh.Channel, in <-chan *ssh.Request) {
						defer ch.Close()
						for req := range in {
							switch req.Type {
							case "exec":
								_ = req.Reply(true, nil)
								_, _ = ch.Write([]byte("exec-ok\n"))
								_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
								return
							default:
								_ = req.Reply(false, nil)
							}
						}
					}(ch, chReqs)
				}
			}(nc)
		}
	}()
	return ln.Addr().String(), hostSigner.PublicKey()
}

type memHostKeys struct {
	mu   sync.Mutex
	keys map[string]string
}

func (m *memHostKeys) SetServerHostKey(_ context.Context, id, hostKey string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.keys == nil {
		m.keys = map[string]string{}
	}
	m.keys[id] = hostKey
	return nil
}

func clientKeyPEM(t *testing.T) (pemStr string, pub ssh.PublicKey) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(block)), signer.PublicKey()
}

func TestSSHDialerRunAndTOFU(t *testing.T) {
	privPEM, clientPub := clientKeyPEM(t)
	addr, hostPub := testSSHServer(t, clientPub)
	host, port, _ := net.SplitHostPort(addr)

	ks := &memHostKeys{}
	d := NewSSHDialer(ks)
	srv := &store.Server{ID: "srv_real", Driver: "ssh", Host: host, Username: "deploy"}
	_, _ = fmt.Sscan(port, &srv.Port)
	key := &store.SSHKey{ID: "key_real", PrivateKey: privPEM}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn, err := d.Dial(ctx, srv, key)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	// TOFU pinned the host key
	wantLine := hostPub.Type() + " " + ssh.FingerprintSHA256(hostPub)
	if ks.keys["srv_real"] != wantLine {
		t.Fatalf("host key not pinned: %q != %q", ks.keys["srv_real"], wantLine)
	}

	res, err := conn.Run(ctx, "echo hi", RunOpts{Timeout: 5 * time.Second})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if res.ExitCode != 0 || res.Stdout != "exec-ok\n" {
		t.Fatalf("run result: %+v", res)
	}

	// second dial reuses the pool and still matches the pinned key
	if _, err := d.Dial(ctx, srv, key); err != nil {
		t.Fatalf("re-dial: %v", err)
	}

	// a mismatched pinned key must be rejected
	d.Invalidate(srv.ID)
	srv.HostKey = "ssh-ed25519 SHA256:DIFFERENT"
	if _, err := d.Dial(ctx, srv, key); !errors.Is(err, ErrHostKey) {
		t.Fatalf("want ErrHostKey, got %v", err)
	}
}

func TestSSHDialerAuthFailure(t *testing.T) {
	privPEM, _ := clientKeyPEM(t)
	otherPEM, otherPub := clientKeyPEM(t)
	_ = otherPEM
	addr, _ := testSSHServer(t, otherPub) // server only trusts the OTHER key
	host, port, _ := net.SplitHostPort(addr)

	d := NewSSHDialer(&memHostKeys{})
	srv := &store.Server{ID: "srv_auth", Driver: "ssh", Host: host, Username: "deploy"}
	_, _ = fmt.Sscan(port, &srv.Port)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := d.Dial(ctx, srv, &store.SSHKey{PrivateKey: privPEM})
	if !errors.Is(err, ErrAuthFailed) {
		t.Fatalf("want ErrAuthFailed, got %v", err)
	}
}

func TestSSHDialerNoKey(t *testing.T) {
	d := NewSSHDialer(&memHostKeys{})
	_, err := d.Dial(context.Background(), &store.Server{ID: "x", Driver: "ssh", Host: "127.0.0.1", Port: 1}, nil)
	if !errors.Is(err, ErrAuthFailed) {
		t.Fatalf("want ErrAuthFailed for missing key, got %v", err)
	}
}
