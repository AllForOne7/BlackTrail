package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/AllForOne7/BlackTrail/internal/audit"
)

// AuditStore reads the journal. It never writes: the journal is written by the
// code that makes the changes, in the same transaction, and the application
// role has no right to change or delete what is there.
type AuditStore struct{ *Store }

// NewAuditStore returns the reader of the journal on the same connections.
func NewAuditStore(s *Store) *AuditStore { return &AuditStore{s} }

var _ audit.Store = (*AuditStore)(nil)

const eventColumns = `l.id, l.created_at, coalesce(l.actor_id, 0), l.actor_handle, l.action, l.target_type, coalesce(l.target_id, 0), l.details`

func scanEvent(row pgx.Row) (audit.Event, error) {
	var e audit.Event
	var raw []byte
	if err := row.Scan(&e.ID, &e.At, &e.ActorID, &e.ActorHandle, &e.Action, &e.TargetType, &e.TargetID, &raw); err != nil {
		return e, err
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &e.Details); err != nil {
			e.Details = nil // an entry that cannot be read is still listed
		}
	}
	return e, nil
}

func (s *AuditStore) List(ctx context.Context, f audit.Filter, limit, offset int) ([]audit.Event, int, error) {
	var args []any
	var where []string
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	if f.Actor != "" {
		where = append(where, `l.actor_handle ILIKE `+arg(likePattern(f.Actor)))
	}
	if f.Action != "" {
		where = append(where, `l.action = `+arg(f.Action))
	}
	if f.TargetType != "" {
		where = append(where, `l.target_type = `+arg(f.TargetType))
		if f.TargetID > 0 {
			where = append(where, `l.target_id = `+arg(f.TargetID))
		}
	}
	if !f.From.IsZero() {
		where = append(where, `l.created_at >= `+arg(f.From))
	}
	if !f.To.IsZero() {
		where = append(where, `l.created_at < `+arg(f.To))
	}
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log l`+cond, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting the journal: %w", err)
	}
	lim, off := arg(limit), arg(offset)
	rows, err := s.pool.Query(ctx, `SELECT `+eventColumns+` FROM audit_log l`+cond+
		` ORDER BY l.created_at DESC, l.id DESC LIMIT `+lim+` OFFSET `+off, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("reading the journal: %w", err)
	}
	defer rows.Close()
	var out []audit.Event
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, e)
	}
	return out, total, rows.Err()
}

func (s *AuditStore) Get(ctx context.Context, id int64) (audit.Event, error) {
	e, err := scanEvent(s.pool.QueryRow(ctx, `SELECT `+eventColumns+` FROM audit_log l WHERE l.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return e, audit.ErrNotFound
	}
	if err != nil {
		return e, fmt.Errorf("reading an entry: %w", err)
	}
	return e, nil
}

func (s *AuditStore) Actions(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT action FROM audit_log ORDER BY action LIMIT 200`)
	if err != nil {
		return nil, fmt.Errorf("listing actions: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
