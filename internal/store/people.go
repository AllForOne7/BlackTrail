package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/AllForOne7/BlackTrail/internal/people"
)

// PeopleStore is the storage of the account pages. Like the editor's, it is
// written here by hand: its changes are several steps in one transaction.
type PeopleStore struct{ *Store }

// NewPeopleStore returns the storage of the account pages on the same connections.
func NewPeopleStore(s *Store) *PeopleStore { return &PeopleStore{s} }

var _ people.Store = (*PeopleStore)(nil)

// auditPerson writes who did what to which account. details never hold a
// password or a hash.
func auditPerson(ctx context.Context, q querier, a people.Actor, action string, target int64, details map[string]any) error {
	raw, err := json.Marshal(details)
	if err != nil {
		return err
	}
	var actor any
	if a.ID != 0 {
		actor = a.ID
	}
	_, err = q.Exec(ctx, `
		INSERT INTO audit_log (actor_id, actor_handle, action, target_type, target_id, details)
		VALUES ($1, $2, $3, 'user', $4, $5)`, actor, a.Handle, action, target, raw)
	return err
}

// lastAdmin tells whether the error is the one of the trigger that keeps an
// active administrator.
func lastAdmin(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23514" && pg.ConstraintName == "users_last_admin"
}

func (s *PeopleStore) List(ctx context.Context, f people.Filter, limit, offset int) ([]people.Row, int, error) {
	var args []any
	var where []string
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	if f.Query != "" {
		where = append(where, `u.handle ILIKE `+arg(likePattern(f.Query)))
	}
	if f.Role != "" {
		where = append(where, `u.role = `+arg(f.Role))
	}
	switch f.State {
	case people.StateActive:
		where = append(where, `u.active`)
	case people.StateBlocked:
		where = append(where, `NOT u.active`)
	}
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM users u`+cond, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting accounts: %w", err)
	}
	lim, off := arg(limit), arg(offset)
	rows, err := s.pool.Query(ctx, `
		SELECT u.id, u.handle, u.role, u.active, u.must_change_password, u.created_at,
		       (SELECT max(last_seen_at) FROM sessions s WHERE s.user_id = u.id),
		       (SELECT count(*) FROM solves v WHERE v.user_id = u.id)::int
		FROM users u`+cond+`
		ORDER BY u.created_at DESC, u.id DESC LIMIT `+lim+` OFFSET `+off, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing accounts: %w", err)
	}
	defer rows.Close()
	var out []people.Row
	for rows.Next() {
		var r people.Row
		var seen *time.Time
		if err := rows.Scan(&r.ID, &r.Handle, &r.Role, &r.Active, &r.MustChange, &r.CreatedAt, &seen, &r.Solves); err != nil {
			return nil, 0, err
		}
		if seen != nil {
			r.LastSeen = *seen
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

func (s *PeopleStore) Account(ctx context.Context, id int64) (people.Account, error) {
	var a people.Account
	var seen *time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT u.id, u.handle, u.role, u.active, u.must_change_password, u.created_at, u.updated_at,
		       (SELECT max(last_seen_at) FROM sessions s WHERE s.user_id = u.id),
		       (SELECT count(*) FROM sessions s WHERE s.user_id = u.id AND s.expires_at > now())::int,
		       (SELECT count(*) FROM solves v WHERE v.user_id = u.id)::int,
		       (SELECT coalesce(sum(v.points), 0) FROM solves v WHERE v.user_id = u.id)::int,
		       (SELECT count(*) FROM attempts t WHERE t.user_id = u.id)::int,
		       (SELECT count(*) FROM tasks k WHERE k.author_id = u.id)::int,
		       (SELECT count(*) FROM articles r WHERE r.author_id = u.id)::int,
		       coalesce(u.group_id, 0), coalesce(g.name, '')
		FROM users u LEFT JOIN study_groups g ON g.id = u.group_id WHERE u.id = $1`, id).Scan(&a.ID, &a.Handle, &a.Role, &a.Active, &a.MustChange, &a.CreatedAt, &a.UpdatedAt,
		&seen, &a.Sessions, &a.Solves, &a.Points, &a.Attempts, &a.Tasks, &a.Articles, &a.GroupID, &a.Group)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, people.ErrNotFound
	}
	if err != nil {
		return a, fmt.Errorf("reading an account: %w", err)
	}
	if seen != nil {
		a.LastSeen = *seen
	}
	rows, err := s.pool.Query(ctx, `
		SELECT created_at, actor_handle, action FROM audit_log
		WHERE target_type = 'user' AND target_id = $1 ORDER BY created_at DESC, id DESC LIMIT 15`, id)
	if err != nil {
		return a, fmt.Errorf("reading the history: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var e people.Event
		if err := rows.Scan(&e.At, &e.Actor, &e.Action); err != nil {
			return a, err
		}
		a.History = append(a.History, e)
	}
	return a, rows.Err()
}

func (s *PeopleStore) Create(ctx context.Context, handle, passwordHash, role string, a people.Actor) (int64, error) {
	var id int64
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			INSERT INTO users (handle, password_hash, role, must_change_password) VALUES ($1, $2, $3, true) RETURNING id`,
			handle, passwordHash, role).Scan(&id); err != nil {
			return err
		}
		return auditPerson(ctx, tx, a, "user.create", id, map[string]any{"role": role})
	})
	if uniqueViolation(err, "users_handle_key") {
		return 0, people.ErrHandleTaken
	}
	if err != nil {
		return 0, fmt.Errorf("creating an account: %w", err)
	}
	return id, nil
}

// lockUser locks the row, so that the checks and the change see one state.
func lockUser(ctx context.Context, tx pgx.Tx, id int64) (role string, active bool, err error) {
	// One lock, taken first, puts the changes of administrators in a line. Without it
	// two of them demoting each other wait for each other's rows and one gets a
	// "deadlock detected" error instead of the answer "last administrator".
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('blacktrail.people'))`); err != nil {
		return "", false, err
	}
	err = tx.QueryRow(ctx, `SELECT role, active FROM users WHERE id = $1 FOR UPDATE`, id).Scan(&role, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, people.ErrNotFound
	}
	return role, active, err
}

func (s *PeopleStore) SetRole(ctx context.Context, id int64, from, to string, a people.Actor) error {
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		role, _, err := lockUser(ctx, tx, id)
		if err != nil {
			return err
		}
		if role != from {
			return people.ErrConflict
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET role = $2, updated_at = now() WHERE id = $1`, id, to); err != nil {
			return err
		}
		// A session of the old role must not live on with the lifetime of that role.
		if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, id); err != nil {
			return err
		}
		return auditPerson(ctx, tx, a, "user.role", id, map[string]any{"from": from, "to": to})
	})
	return mapPeopleError(err, "changing a role")
}

func (s *PeopleStore) SetActive(ctx context.Context, id int64, active bool, a people.Actor) error {
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		_, was, err := lockUser(ctx, tx, id)
		if err != nil {
			return err
		}
		if was == active {
			return nil // nothing to change, nothing to write
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET active = $2, updated_at = now() WHERE id = $1`, id, active); err != nil {
			return err
		}
		action := "user.unblock"
		if !active {
			action = "user.block"
			if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, id); err != nil {
				return err
			}
		}
		return auditPerson(ctx, tx, a, action, id, map[string]any{})
	})
	return mapPeopleError(err, "switching an account")
}

func (s *PeopleStore) ResetPassword(ctx context.Context, id int64, passwordHash string, a people.Actor) error {
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		if _, _, err := lockUser(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET password_hash = $2, must_change_password = true, updated_at = now() WHERE id = $1`, id, passwordHash); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, id); err != nil {
			return err
		}
		return auditPerson(ctx, tx, a, "user.password_reset", id, map[string]any{})
	})
	return mapPeopleError(err, "resetting a password")
}

func (s *PeopleStore) EndSessions(ctx context.Context, id int64, a people.Actor) (int, error) {
	var n int
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		if _, _, err := lockUser(ctx, tx, id); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, id)
		if err != nil {
			return err
		}
		n = int(tag.RowsAffected())
		return auditPerson(ctx, tx, a, "user.sessions_end", id, map[string]any{"sessions": n})
	})
	return n, mapPeopleError(err, "ending sessions")
}

func (s *PeopleStore) Delete(ctx context.Context, id int64, a people.Actor, self bool) error {
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		role, _, err := lockUser(ctx, tx, id)
		if err != nil {
			return err
		}
		// The entry names the role and whether the person asked themselves, never the handle.
		if err := auditPerson(ctx, tx, a, "user.delete", id, map[string]any{"role": role, "self": self}); err != nil {
			return err
		}
		// erase_user turns the name in the older entries into a number and
		// removes the account; the trigger refuses the last administrator.
		var gone bool
		if err := tx.QueryRow(ctx, `SELECT erase_user($1)`, id).Scan(&gone); err != nil {
			return err
		}
		if !gone {
			return people.ErrNotFound
		}
		return nil
	})
	return mapPeopleError(err, "deleting an account")
}

func mapPeopleError(err error, what string) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, people.ErrNotFound), errors.Is(err, people.ErrConflict):
		return err
	case lastAdmin(err):
		return people.ErrLastAdmin
	}
	return fmt.Errorf("%s: %w", what, err)
}
