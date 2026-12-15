// Package store keeps accounts and sessions in PostgreSQL. The queries are in
// queries/*.sql and turned into Go by sqlc.
package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AllForOne7/BlackTrail/internal/auth"
	"github.com/AllForOne7/BlackTrail/internal/store/dbq"
)

// Store implements auth.Store.
type Store struct {
	pool *pgxpool.Pool
	q    *dbq.Queries
}

var _ auth.Store = (*Store)(nil)

// New returns a Store that uses pool.
func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool, q: dbq.New(pool)} }

// inTx runs f in a transaction at READ COMMITTED. The trigger that protects the
// last admin relies on that level, so it is set explicitly.
func (s *Store) inTx(ctx context.Context, f func(*dbq.Queries) error) error {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return err
	}
	if err := f(s.q.WithTx(tx)); err != nil {
		_ = tx.Rollback(ctx)
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) CreateUser(ctx context.Context, handle, passwordHash string, ns auth.NewSession) (auth.User, error) {
	var user auth.User
	err := s.inTx(ctx, func(q *dbq.Queries) error {
		row, err := q.InsertUser(ctx, dbq.InsertUserParams{Handle: handle, PasswordHash: passwordHash})
		if err != nil {
			return err
		}
		user = auth.User{ID: row.ID, Handle: row.Handle, Role: row.Role, Active: row.Active,
			MustChange: row.MustChangePassword, CreatedAt: row.CreatedAt}
		return q.InsertSession(ctx, dbq.InsertSessionParams{
			TokenHash: ns.TokenHash, UserID: row.ID, Now: ns.Now, ExpiresAt: ns.ExpiresAt})
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == "users_handle_key" {
		return auth.User{}, auth.ErrHandleTaken
	}
	if err != nil {
		return auth.User{}, fmt.Errorf("creating a user: %w", err)
	}
	return user, nil
}

func (s *Store) AccountByHandle(ctx context.Context, handle string) (auth.Account, error) {
	row, err := s.q.AccountByHandle(ctx, handle)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.Account{}, auth.ErrNotFound
	}
	if err != nil {
		return auth.Account{}, fmt.Errorf("finding an account: %w", err)
	}
	return account(row.ID, row.Handle, row.PasswordHash, row.Role, row.Active, row.MustChangePassword, row.CreatedAt), nil
}

func (s *Store) AccountByID(ctx context.Context, id int64) (auth.Account, error) {
	row, err := s.q.AccountByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.Account{}, auth.ErrNotFound
	}
	if err != nil {
		return auth.Account{}, fmt.Errorf("finding an account: %w", err)
	}
	return account(row.ID, row.Handle, row.PasswordHash, row.Role, row.Active, row.MustChangePassword, row.CreatedAt), nil
}

func account(id int64, handle, hash, role string, active, must bool, created time.Time) auth.Account {
	return auth.Account{
		User:         auth.User{ID: id, Handle: handle, Role: role, Active: active, MustChange: must, CreatedAt: created},
		PasswordHash: hash,
	}
}

func (s *Store) StartSession(ctx context.Context, userID int64, passwordHash string, ns auth.NewSession) (bool, error) {
	started := false
	err := s.inTx(ctx, func(q *dbq.Queries) error {
		n, err := q.InsertSessionIfCurrent(ctx, dbq.InsertSessionIfCurrentParams{
			TokenHash: ns.TokenHash, Now: ns.Now, ExpiresAt: ns.ExpiresAt, UserID: userID, PasswordHash: passwordHash})
		if err != nil {
			return err
		}
		if started = n == 1; !started {
			return nil
		}
		return q.TrimSessions(ctx, dbq.TrimSessionsParams{UserID: userID, Keep: auth.MaxSessions})
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23503" { // the account was deleted meanwhile
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("starting a session: %w", err)
	}
	return started, nil
}

func (s *Store) SessionByHash(ctx context.Context, tokenHash []byte, now time.Time) (auth.SessionInfo, error) {
	row, err := s.q.SessionByHash(ctx, dbq.SessionByHashParams{TokenHash: tokenHash, Now: now})
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.SessionInfo{}, auth.ErrNotFound
	}
	if err != nil {
		return auth.SessionInfo{}, fmt.Errorf("finding a session: %w", err)
	}
	return auth.SessionInfo{
		User: auth.User{ID: row.ID, Handle: row.Handle, Role: row.Role, Active: row.Active,
			MustChange: row.MustChangePassword, CreatedAt: row.CreatedAt},
		Lang: row.Lang, Theme: row.Theme, LastSeenAt: row.LastSeenAt, ExpiresAt: row.ExpiresAt,
	}, nil
}

func (s *Store) TouchSession(ctx context.Context, tokenHash []byte, now time.Time, gap time.Duration) error {
	return s.q.TouchSession(ctx, dbq.TouchSessionParams{TokenHash: tokenHash, Now: now, OlderThan: now.Add(-gap)})
}

func (s *Store) EndSession(ctx context.Context, tokenHash []byte) error {
	return s.q.EndSession(ctx, tokenHash)
}

func (s *Store) EndUserSessions(ctx context.Context, userID int64) error {
	return s.q.EndUserSessions(ctx, userID)
}

func (s *Store) ChangePassword(ctx context.Context, userID int64, oldHash, newHash string, keep []byte, now time.Time) (bool, error) {
	if keep == nil {
		keep = []byte{} // no session is kept: every token hash differs from the empty value
	}
	changed := false
	err := s.inTx(ctx, func(q *dbq.Queries) error {
		n, err := q.ReplacePasswordHash(ctx, dbq.ReplacePasswordHashParams{ID: userID, OldHash: oldHash, NewHash: newHash, Now: now})
		if err != nil {
			return err
		}
		if changed = n == 1; !changed {
			return nil
		}
		return q.EndOtherSessions(ctx, dbq.EndOtherSessionsParams{UserID: userID, Keep: keep})
	})
	if err != nil {
		return false, fmt.Errorf("changing a password: %w", err)
	}
	return changed, nil
}

func (s *Store) RotateHash(ctx context.Context, userID int64, oldHash, newHash string, now time.Time) error {
	_, err := s.q.RotatePasswordHash(ctx, dbq.RotatePasswordHashParams{ID: userID, OldHash: oldHash, NewHash: newHash, Now: now})
	return err
}

func (s *Store) DeleteStaleSessions(ctx context.Context, now time.Time, maxIdle time.Duration) (int64, error) {
	return s.q.DeleteStaleSessions(ctx, dbq.DeleteStaleSessionsParams{Now: now, IdleBefore: now.Add(-maxIdle)})
}

func (s *Store) ProfileByID(ctx context.Context, id int64) (auth.Profile, error) {
	row, err := s.q.ProfileByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.Profile{}, auth.ErrNotFound
	}
	if err != nil {
		return auth.Profile{}, fmt.Errorf("reading a profile: %w", err)
	}
	return auth.Profile{Lang: row.Lang, Theme: row.Theme, About: row.About}, nil
}

func (s *Store) UpdateProfile(ctx context.Context, id int64, p auth.Profile, now time.Time) error {
	n, err := s.q.UpdateProfile(ctx, dbq.UpdateProfileParams{ID: id, Lang: p.Lang, Theme: p.Theme, About: p.About, Now: now})
	if err != nil {
		return fmt.Errorf("saving a profile: %w", err)
	}
	if n == 0 {
		return auth.ErrNotFound
	}
	return nil
}

// CreateStaff adds an account with a temporary password and writes the audit
// entry in the same transaction: either both exist or neither.
func (s *Store) CreateStaff(ctx context.Context, handle, passwordHash, role, actor string) (auth.User, error) {
	var user auth.User
	err := s.inTx(ctx, func(q *dbq.Queries) error {
		row, err := q.InsertStaff(ctx, dbq.InsertStaffParams{Handle: handle, PasswordHash: passwordHash, Role: role})
		if err != nil {
			return err
		}
		user = auth.User{ID: row.ID, Handle: row.Handle, Role: row.Role, Active: row.Active,
			MustChange: row.MustChangePassword, CreatedAt: row.CreatedAt}
		return q.InsertAudit(ctx, dbq.InsertAuditParams{
			ActorHandle: actor, Action: "user.create", TargetType: "user", TargetID: row.ID,
			Details: []byte(`{"role":"` + role + `"}`)})
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == "users_handle_key" {
		return auth.User{}, auth.ErrHandleTaken
	}
	if err != nil {
		return auth.User{}, fmt.Errorf("creating an account: %w", err)
	}
	return user, nil
}

// SetTemporaryPassword replaces the password, demands a change at the next
// sign-in, ends every session and writes the audit entry, in one transaction.
func (s *Store) SetTemporaryPassword(ctx context.Context, userID int64, passwordHash, actor string, now time.Time) error {
	err := s.inTx(ctx, func(q *dbq.Queries) error {
		n, err := q.SetTemporaryPassword(ctx, dbq.SetTemporaryPasswordParams{ID: userID, PasswordHash: passwordHash, Now: now})
		if err != nil {
			return err
		}
		if n == 0 {
			return auth.ErrNotFound
		}
		if err := q.EndUserSessions(ctx, userID); err != nil {
			return err
		}
		return q.InsertAudit(ctx, dbq.InsertAuditParams{
			ActorHandle: actor, Action: "user.password_reset", TargetType: "user", TargetID: userID, Details: []byte(`{}`)})
	})
	if errors.Is(err, auth.ErrNotFound) {
		return err
	}
	if err != nil {
		return fmt.Errorf("resetting a password: %w", err)
	}
	return nil
}
