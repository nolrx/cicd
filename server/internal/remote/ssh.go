package remote

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"igame.github.com/cicd/server/internal/store"
)

const (
	dialTimeout    = 10 * time.Second
	defaultRunTime = 5 * time.Minute
	idleTimeout    = 5 * time.Minute
)

// HostKeyStore persists TOFU-pinned host keys (implemented by *store.Store).
type HostKeyStore interface {
	SetServerHostKey(ctx context.Context, id, hostKey string) error
}

// SSHDialer opens real SSH connections, pooling one client per server. Host
// keys are pinned on first use (TOFU): the first connection records the key,
// later connections require an exact match.
type SSHDialer struct {
	keys HostKeyStore

	mu   sync.Mutex
	pool map[string]*pooledClient // serverID -> live client
}

type pooledClient struct {
	client   *ssh.Client
	lastUsed time.Time
}

// NewSSHDialer returns a pooling SSH dialer that persists TOFU host keys via ks.
func NewSSHDialer(ks HostKeyStore) *SSHDialer {
	d := &SSHDialer{keys: ks, pool: map[string]*pooledClient{}}
	go d.reapIdle()
	return d
}

func (d *SSHDialer) reapIdle() {
	for range time.Tick(time.Minute) {
		d.mu.Lock()
		for id, pc := range d.pool {
			if time.Since(pc.lastUsed) > idleTimeout {
				_ = pc.client.Close()
				delete(d.pool, id)
			}
		}
		d.mu.Unlock()
	}
}

// Invalidate drops the pooled client for a server (call after config changes).
func (d *SSHDialer) Invalidate(serverID string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if pc, ok := d.pool[serverID]; ok {
		_ = pc.client.Close()
		delete(d.pool, serverID)
	}
}

// Dial returns a pooled connection, establishing one if needed.
func (d *SSHDialer) Dial(ctx context.Context, srv *store.Server, key *store.SSHKey) (Conn, error) {
	d.mu.Lock()
	if pc, ok := d.pool[srv.ID]; ok {
		pc.lastUsed = time.Now()
		d.mu.Unlock()
		// Liveness probe; a dead client is dropped and redialed.
		if _, _, err := pc.client.SendRequest("keepalive@cicd", true, nil); err == nil {
			return &sshConn{client: pc.client, dialer: d, serverID: srv.ID}, nil
		}
		d.Invalidate(srv.ID)
		d.mu.Lock()
	}
	d.mu.Unlock()

	if key == nil || key.PrivateKey == "" {
		return nil, fmt.Errorf("%w: 服务器未绑定 SSH 密钥", ErrAuthFailed)
	}
	signer, err := ssh.ParsePrivateKey([]byte(key.PrivateKey))
	if err != nil {
		return nil, fmt.Errorf("%w: 私钥解析失败: %v", ErrAuthFailed, err)
	}

	cfg := &ssh.ClientConfig{
		User:            srv.Username,
		Auth:            []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: d.hostKeyCallback(srv),
		Timeout:         dialTimeout,
	}
	addr := net.JoinHostPort(srv.Host, fmt.Sprintf("%d", srv.Port))
	client, err := ssh.Dial("tcp", addr, cfg)
	if err != nil {
		return nil, classifyDialErr(err)
	}
	d.mu.Lock()
	d.pool[srv.ID] = &pooledClient{client: client, lastUsed: time.Now()}
	d.mu.Unlock()
	return &sshConn{client: client, dialer: d, serverID: srv.ID}, nil
}

// hostKeyCallback implements TOFU: pin on first connect, strict match after.
func (d *SSHDialer) hostKeyCallback(srv *store.Server) ssh.HostKeyCallback {
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		line := key.Type() + " " + ssh.FingerprintSHA256(key)
		if srv.HostKey == "" {
			if d.keys != nil {
				if err := d.keys.SetServerHostKey(context.Background(), srv.ID, line); err != nil {
					return err
				}
			}
			srv.HostKey = line
			return nil
		}
		if srv.HostKey != line {
			return fmt.Errorf("%w: 记录 %q 实际 %q", ErrHostKey, srv.HostKey, line)
		}
		return nil
	}
}

func classifyDialErr(err error) error {
	msg := err.Error()
	switch {
	case errors.Is(err, ErrHostKey) || strings.Contains(msg, "host key mismatch"):
		return fmt.Errorf("%w: %v", ErrHostKey, err)
	case strings.Contains(msg, "unable to authenticate") || strings.Contains(msg, "no supported methods"):
		return fmt.Errorf("%w: %v", ErrAuthFailed, err)
	case strings.Contains(msg, "connection refused"):
		return fmt.Errorf("%w: %v", ErrRefused, err)
	case strings.Contains(msg, "i/o timeout") || strings.Contains(msg, "deadline"):
		return fmt.Errorf("%w: %v", ErrTimeout, err)
	default:
		return fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
}

// ---- sshConn ---------------------------------------------------------------

type sshConn struct {
	client   *ssh.Client
	dialer   *SSHDialer
	serverID string
}

func (c *sshConn) Run(ctx context.Context, cmd string, opts RunOpts) (Result, error) {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultRunTime
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	sess, err := c.client.NewSession()
	if err != nil {
		return Result{}, classifyDialErr(err)
	}
	defer sess.Close()

	start := time.Now()
	var stdout, stderr strings.Builder
	var wg sync.WaitGroup

	pipe := func(r io.Reader, sink *strings.Builder, stream string) {
		defer wg.Done()
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for sc.Scan() {
			line := sc.Text()
			sink.WriteString(line)
			sink.WriteByte('\n')
			if opts.OnLine != nil {
				opts.OnLine(stream, line)
			}
		}
	}
	outPipe, err := sess.StdoutPipe()
	if err != nil {
		return Result{}, err
	}
	errPipe, err := sess.StderrPipe()
	if err != nil {
		return Result{}, err
	}
	wg.Add(2)
	go pipe(outPipe, &stdout, "stdout")
	go pipe(errPipe, &stderr, "stderr")

	if err := sess.Start(cmd); err != nil {
		return Result{}, err
	}
	done := make(chan error, 1)
	go func() { wg.Wait(); done <- sess.Wait() }()

	select {
	case <-ctx.Done():
		_ = sess.Signal(ssh.SIGKILL)
		return Result{Stdout: stdout.String(), Stderr: stderr.String(), Latency: time.Since(start)},
			fmt.Errorf("%w: 命令超时 (%s)", ErrTimeout, timeout)
	case err := <-done:
		res := Result{Stdout: stdout.String(), Stderr: stderr.String(), Latency: time.Since(start)}
		var exitErr *ssh.ExitError
		if errors.As(err, &exitErr) {
			res.ExitCode = exitErr.ExitStatus()
			return res, nil // non-zero exit is data, not a transport error
		}
		return res, err
	}
}

// Upload copies a local file or directory tree to remotePath over SFTP,
// creating parent directories as needed.
func (c *sshConn) Upload(ctx context.Context, localPath, remotePath string) error {
	cli, err := sftp.NewClient(c.client)
	if err != nil {
		return err
	}
	defer cli.Close()

	info, err := os.Stat(localPath)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return sftpCopyFile(cli, localPath, remotePath, info.Mode())
	}
	return filepath.WalkDir(localPath, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, err := filepath.Rel(localPath, p)
		if err != nil {
			return err
		}
		target := path.Join(remotePath, filepath.ToSlash(rel))
		if d.IsDir() {
			return cli.MkdirAll(target)
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		return sftpCopyFile(cli, p, target, fi.Mode())
	})
}

func sftpCopyFile(cli *sftp.Client, local, remote string, mode fs.FileMode) error {
	if err := cli.MkdirAll(path.Dir(remote)); err != nil {
		return err
	}
	src, err := os.Open(local)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := cli.Create(remote)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		return err
	}
	if err := dst.Close(); err != nil {
		return err
	}
	return cli.Chmod(remote, mode.Perm())
}

// Shell opens an interactive PTY shell session.
func (c *sshConn) Shell(_ context.Context, pty PtyConfig) (io.ReadWriteCloser, error) {
	sess, err := c.client.NewSession()
	if err != nil {
		return nil, err
	}
	term := pty.Term
	if term == "" {
		term = "xterm-256color"
	}
	cols, rows := pty.Cols, pty.Rows
	if cols <= 0 {
		cols = 120
	}
	if rows <= 0 {
		rows = 32
	}
	modes := ssh.TerminalModes{ssh.ECHO: 1, ssh.TTY_OP_ISPEED: 14400, ssh.TTY_OP_OSPEED: 14400}
	if err := sess.RequestPty(term, rows, cols, modes); err != nil {
		sess.Close()
		return nil, err
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		sess.Close()
		return nil, err
	}
	stdout, err := sess.StdoutPipe()
	if err != nil {
		sess.Close()
		return nil, err
	}
	sess.Stderr = nil // merged into the PTY stream
	if err := sess.Shell(); err != nil {
		sess.Close()
		return nil, err
	}
	return &shellStream{sess: sess, in: stdin, out: stdout}, nil
}

// Close is a no-op: the underlying client stays pooled. Use Dialer.Invalidate
// to force-close.
func (c *sshConn) Close() error { return nil }

type shellStream struct {
	sess *ssh.Session
	in   io.WriteCloser
	out  io.Reader
}

func (s *shellStream) Read(p []byte) (int, error)  { return s.out.Read(p) }
func (s *shellStream) Write(p []byte) (int, error) { return s.in.Write(p) }
func (s *shellStream) Close() error {
	_ = s.in.Close()
	return s.sess.Close()
}

// Resize propagates a browser window-size change to the remote PTY.
func (s *shellStream) Resize(cols, rows int) error {
	return s.sess.WindowChange(rows, cols)
}
