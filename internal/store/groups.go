package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/AllForOne7/BlackTrail/internal/groups"
)

// GroupStore is the storage of study groups.
type GroupStore struct{ *Store }

// NewGroupStore returns the storage of groups on the same connections.
func NewGroupStore(s *Store) *GroupStore { return &GroupStore{s} }

var _ groups.Store = (*GroupStore)(nil)

func auditGroup(ctx context.Context, q querier, a groups.Actor, action, targetType string, target int64, details map[string]any) error {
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
		VALUES ($1, $2, $3, $4, $5, $6)`, actor, a.Handle, action, targetType, target, raw)
	return err
}

func mapGroupError(err error, what string) error {
	var pg *pgconn.PgError
	switch {
	case err == nil:
		return nil
	case errors.Is(err, groups.ErrNotFound), errors.Is(err, groups.ErrTooMany), errors.Is(err, groups.ErrNameTaken):
		return err
	case errors.As(err, &pg) && pg.Code == "23505":
		return groups.ErrNameTaken
	case errors.As(err, &pg) && pg.Code == "23503": // the group went away meanwhile
		return groups.ErrNotFound
	case errors.As(err, &pg) && pg.Code == "23514":
		return groups.ErrName
	}
	return fmt.Errorf("%s: %w", what, err)
}

func (s *GroupStore) List(ctx context.Context) ([]groups.Group, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT g.id, g.name, count(u.id)::int
		FROM study_groups g LEFT JOIN users u ON u.group_id = g.id
		GROUP BY g.id ORDER BY lower(g.name), g.id LIMIT $1`, groups.MaxGroups)
	if err != nil {
		return nil, fmt.Errorf("listing groups: %w", err)
	}
	defer rows.Close()
	var out []groups.Group
	for rows.Next() {
		var g groups.Group
		if err := rows.Scan(&g.ID, &g.Name, &g.Members); err != nil {
			return nil, fmt.Errorf("reading a group: %w", err)
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *GroupStore) Group(ctx context.Context, id int64) (groups.Group, []groups.Member, error) {
	var g groups.Group
	err := s.pool.QueryRow(ctx, `SELECT id, name FROM study_groups WHERE id = $1`, id).Scan(&g.ID, &g.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		return g, nil, groups.ErrNotFound
	}
	if err != nil {
		return g, nil, fmt.Errorf("reading a group: %w", err)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, handle, role FROM users WHERE group_id = $1 ORDER BY lower(handle) LIMIT 1000`, id)
	if err != nil {
		return g, nil, fmt.Errorf("listing members: %w", err)
	}
	defer rows.Close()
	var members []groups.Member
	for rows.Next() {
		var m groups.Member
		if err := rows.Scan(&m.ID, &m.Handle, &m.Role); err != nil {
			return g, nil, fmt.Errorf("reading a member: %w", err)
		}
		members = append(members, m)
	}
	g.Members = len(members)
	return g, members, rows.Err()
}

func (s *GroupStore) Create(ctx context.Context, name string, a groups.Actor) (int64, error) {
	var id int64
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM study_groups`).Scan(&n); err != nil {
			return err
		}
		if n >= groups.MaxGroups {
			return groups.ErrTooMany
		}
		if err := tx.QueryRow(ctx, `INSERT INTO study_groups (name) VALUES ($1) RETURNING id`, name).Scan(&id); err != nil {
			return err
		}
		return auditGroup(ctx, tx, a, "group.create", "group", id, map[string]any{"name": name})
	})
	return id, mapGroupError(err, "creating a group")
}

func (s *GroupStore) Rename(ctx context.Context, id int64, name string, a groups.Actor) error {
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		var old string
		err := tx.QueryRow(ctx, `SELECT name FROM study_groups WHERE id = $1 FOR UPDATE`, id).Scan(&old)
		if errors.Is(err, pgx.ErrNoRows) {
			return groups.ErrNotFound
		}
		if err != nil {
			return err
		}
		if old == name {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE study_groups SET name = $2 WHERE id = $1`, id, name); err != nil {
			return err
		}
		return auditGroup(ctx, tx, a, "group.rename", "group", id, map[string]any{"from": old, "to": name})
	})
	return mapGroupError(err, "renaming a group")
}

func (s *GroupStore) Delete(ctx context.Context, id int64, a groups.Actor) error {
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		var name string
		var members int
		err := tx.QueryRow(ctx, `
			SELECT g.name, (SELECT count(*)::int FROM users u WHERE u.group_id = g.id)
			FROM study_groups g WHERE g.id = $1 FOR UPDATE`, id).Scan(&name, &members)
		if errors.Is(err, pgx.ErrNoRows) {
			return groups.ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM study_groups WHERE id = $1`, id); err != nil {
			return err
		}
		return auditGroup(ctx, tx, a, "group.delete", "group", id, map[string]any{"name": name, "members": members})
	})
	return mapGroupError(err, "deleting a group")
}

func (s *GroupStore) AddMembers(ctx context.Context, id int64, handles []string, a groups.Actor) (int, []string, error) {
	var added int
	var missing []string
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		var name string
		err := tx.QueryRow(ctx, `SELECT name FROM study_groups WHERE id = $1 FOR SHARE`, id).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return groups.ErrNotFound
		}
		if err != nil {
			return err
		}
		lower := make([]string, len(handles))
		for i, h := range handles {
			lower[i] = strings.ToLower(h)
		}
		rows, err := tx.Query(ctx, `
			UPDATE users SET group_id = $1, updated_at = now()
			WHERE lower(handle) = ANY($2) AND role = 'student' AND group_id IS DISTINCT FROM $1
			RETURNING id, lower(handle)`, id, lower)
		if err != nil {
			return err
		}
		done := map[string]int64{}
		for rows.Next() {
			var uid int64
			var h string
			if err := rows.Scan(&uid, &h); err != nil {
				rows.Close()
				return err
			}
			done[h] = uid
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, uid := range done {
			if err := auditGroup(ctx, tx, a, "user.group", "user", uid, map[string]any{"group": name, "group_id": id}); err != nil {
				return err
			}
		}
		added = len(done)
		// Somebody who is in the group already is not missing.
		var inGroup []string
		err = tx.QueryRow(ctx, `SELECT coalesce(array_agg(lower(handle)), '{}') FROM users WHERE group_id = $1 AND lower(handle) = ANY($2)`, id, lower).Scan(&inGroup)
		if err != nil {
			return err
		}
		have := map[string]bool{}
		for _, h := range inGroup {
			have[h] = true
		}
		for i, h := range handles {
			if !have[lower[i]] {
				missing = append(missing, h)
			}
		}
		return nil
	})
	return added, missing, mapGroupError(err, "adding people to a group")
}

func (s *GroupStore) Move(ctx context.Context, userID, groupID int64, a groups.Actor) error {
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		var was *int64
		err := tx.QueryRow(ctx, `SELECT group_id FROM users WHERE id = $1 FOR UPDATE`, userID).Scan(&was)
		if errors.Is(err, pgx.ErrNoRows) {
			return groups.ErrNotFound
		}
		if err != nil {
			return err
		}
		var to any // NULL: no group
		name := ""
		if groupID != 0 {
			to = groupID
			err := tx.QueryRow(ctx, `SELECT name FROM study_groups WHERE id = $1 FOR SHARE`, groupID).Scan(&name)
			if errors.Is(err, pgx.ErrNoRows) {
				return groups.ErrNotFound
			}
			if err != nil {
				return err
			}
		}
		if (was == nil && groupID == 0) || (was != nil && *was == groupID) {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET group_id = $2, updated_at = now() WHERE id = $1`, userID, to); err != nil {
			return err
		}
		return auditGroup(ctx, tx, a, "user.group", "user", userID, map[string]any{"group": name, "group_id": groupID})
	})
	return mapGroupError(err, "moving a person to a group")
}

func (s *GroupStore) Of(ctx context.Context, userID int64) (int64, error) {
	var id *int64
	err := s.pool.QueryRow(ctx, `SELECT group_id FROM users WHERE id = $1`, userID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, groups.ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("reading a group of a person: %w", err)
	}
	if id == nil {
		return 0, nil
	}
	return *id, nil
}
