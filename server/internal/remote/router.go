package remote

import (
	"context"

	"igame.github.com/cicd/server/internal/store"
)

// Router picks the dialer by the server's driver field. This is the single
// entry point handed to the API server and the job engine.
type Router struct {
	Mock Dialer
	SSH  Dialer
}

// NewRouter wires the standard mock + pooled-SSH dialers.
func NewRouter(st *store.Store) *Router {
	return &Router{Mock: NewMockDialer(), SSH: NewSSHDialer(st)}
}

// Dial connects using the dialer matching srv.Driver ("mock" by default).
func (r *Router) Dial(ctx context.Context, srv *store.Server, key *store.SSHKey) (Conn, error) {
	if srv.Driver == "ssh" {
		return r.SSH.Dial(ctx, srv, key)
	}
	return r.Mock.Dial(ctx, srv, key)
}

// DialServer loads the server's key (if bound) and dials.
func DialServer(ctx context.Context, d Dialer, st *store.Store, srv *store.Server) (Conn, error) {
	var key *store.SSHKey
	if srv.SSHKeyID != "" {
		k, err := st.GetSSHKey(ctx, srv.SSHKeyID)
		if err == nil {
			key = k
		}
	}
	return d.Dial(ctx, srv, key)
}
