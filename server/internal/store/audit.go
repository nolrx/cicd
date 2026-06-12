package store

import (
	"context"
	"strings"
)

const auditCols = `id, ts, COALESCE(actor_role,''), COALESCE(actor_user,''), COALESCE(session_id,''), action,
	COALESCE(target_type,''), COALESCE(target_id,''), outcome, COALESCE(reason,''),
	COALESCE(before,''), COALESCE(after,''), COALESCE(request_id,''), COALESCE(ip,''), COALESCE(meta,'')`

func scanAudit(sc interface{ Scan(...any) error }) (*AuditEntry, error) {
	var a AuditEntry
	err := sc.Scan(&a.ID, &a.Ts, &a.ActorRole, &a.ActorUser, &a.SessionID, &a.Action, &a.TargetType, &a.TargetID,
		&a.Outcome, &a.Reason, &a.Before, &a.After, &a.RequestID, &a.IP, &a.Meta)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// InsertAudit writes an audit row, returning the populated entry (with id/ts).
func (s *Store) InsertAudit(ctx context.Context, a *AuditEntry) (*AuditEntry, error) {
	if a.Ts == 0 {
		a.Ts = NowMillis()
	}
	if a.Outcome == "" {
		a.Outcome = "allowed"
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO audit_log
		(ts, actor_role, actor_user, session_id, action, target_type, target_id, outcome, reason, before, after, request_id, ip, meta)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		a.Ts, nullStr(a.ActorRole), nullStr(a.ActorUser), nullStr(a.SessionID), a.Action, nullStr(a.TargetType), nullStr(a.TargetID),
		a.Outcome, nullStr(a.Reason), nullStr(a.Before), nullStr(a.After), nullStr(a.RequestID), nullStr(a.IP), nullStr(a.Meta))
	if err != nil {
		return nil, err
	}
	a.ID, _ = res.LastInsertId()
	return a, nil
}

// AuditFilter narrows ListAudit.
type AuditFilter struct {
	Action  string // exact match
	Outcome string
	Search  string // LIKE over action/reason/target_id
	SinceID int64  // id > SinceID (for live tailing)
	Limit   int
	Offset  int
}

// ListAudit returns audit entries, most recent first (unless SinceID is set, in
// which case ascending by id for streaming).
func (s *Store) ListAudit(ctx context.Context, f AuditFilter) ([]AuditEntry, error) {
	var where []string
	var args []any
	if f.Action != "" {
		where = append(where, "action=?")
		args = append(args, f.Action)
	}
	if f.Outcome != "" {
		where = append(where, "outcome=?")
		args = append(args, f.Outcome)
	}
	if f.Search != "" {
		where = append(where, "(action LIKE ? OR reason LIKE ? OR target_id LIKE ?)")
		like := "%" + f.Search + "%"
		args = append(args, like, like, like)
	}
	order := "DESC"
	if f.SinceID > 0 {
		where = append(where, "id > ?")
		args = append(args, f.SinceID)
		order = "ASC"
	}
	q := `SELECT ` + auditCols + ` FROM audit_log`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY id " + order
	if f.Limit > 0 {
		q += " LIMIT ?"
		args = append(args, f.Limit)
		if f.Offset > 0 {
			q += " OFFSET ?"
			args = append(args, f.Offset)
		}
	}
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		a, err := scanAudit(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}
