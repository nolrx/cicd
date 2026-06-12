// Package audit provides a single choke point for writing audit-log entries,
// pulling actor identity (role, session, request id, ip) from the request
// context so call sites only specify the action and target.
package audit

import (
	"context"

	"igame.github.com/cicd/server/internal/reqctx"
	"igame.github.com/cicd/server/internal/store"
)

// Outcome values.
const (
	Allowed = "allowed"
	Denied  = "denied"
	Blocked = "blocked"
	Failed  = "failed"
)

// Auditor writes audit entries to the store.
type Auditor struct {
	Store *store.Store
}

// New returns an Auditor.
func New(s *store.Store) *Auditor { return &Auditor{Store: s} }

// Params describes one audit event. Actor fields are filled from context.
type Params struct {
	Action     string
	TargetType string
	TargetID   string
	Outcome    string // defaults to Allowed
	Reason     string
	Before     string
	After      string
	Meta       string
}

// Write records an audit entry. Failures are swallowed (returns the error for
// callers that care) so auditing never breaks the request path.
func (a *Auditor) Write(ctx context.Context, p Params) {
	if a == nil || a.Store == nil {
		return
	}
	if p.Outcome == "" {
		p.Outcome = Allowed
	}
	_, _ = a.Store.InsertAudit(ctx, &store.AuditEntry{
		ActorRole:  reqctx.Role(ctx),
		ActorUser:  reqctx.Username(ctx),
		SessionID:  reqctx.Session(ctx),
		Action:     p.Action,
		TargetType: p.TargetType,
		TargetID:   p.TargetID,
		Outcome:    p.Outcome,
		Reason:     p.Reason,
		Before:     p.Before,
		After:      p.After,
		RequestID:  reqctx.RequestID(ctx),
		IP:         reqctx.IP(ctx),
		Meta:       p.Meta,
	})
}
