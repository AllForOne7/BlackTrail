package database

import (
	"context"
	"errors"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pressly/goose/v3"

	"github.com/AllForOne7/BlackTrail/migrations"
)

// ErrSchemaBehind says that the database lacks migrations this build needs.
var ErrSchemaBehind = errors.New("the database schema is older than this build: apply the migrations (blacktrail migrate, see docs/deploy.md)")

// Querier is what CheckSchema needs; a pool and a connection both are one.
type Querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// latest is the number of the newest migration built into the binary.
func latest() (int64, error) {
	names, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		return 0, err
	}
	var max int64
	for _, name := range names {
		v, err := goose.NumericComponent(name)
		if err != nil {
			return 0, fmt.Errorf("migration %s: %w", name, err)
		}
		if v > max {
			max = v
		}
	}
	return max, nil
}

// CheckSchema returns ErrSchemaBehind when the database is not yet at the
// newest migration of this build. A database ahead of the build passes: that is
// what a step back to the previous version looks like.
func CheckSchema(ctx context.Context, db Querier) error {
	want, err := latest()
	if err != nil {
		return err
	}
	var have int64
	err = db.QueryRow(ctx, `SELECT COALESCE(max(version_id), 0) FROM goose_db_version`).Scan(&have)
	var pg *pgconn.PgError
	switch {
	case errors.As(err, &pg) && pg.Code == "42P01": // no such table: never migrated
		return ErrSchemaBehind
	case err != nil:
		return fmt.Errorf("read the schema version: %w", err)
	case have < want:
		return fmt.Errorf("%w: at version %d, needs %d", ErrSchemaBehind, have, want)
	}
	return nil
}
