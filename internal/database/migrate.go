// Package database applies the schema and grants the application role its rights.
package database

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/AllForOne7/BlackTrail/migrations"
)

// Migrate applies pending migrations as the owner of the schema and then grants
// data access to appRole. An empty appRole, or the owner itself, gets no grants.
func Migrate(ctx context.Context, ownerURL, appRole string, log *slog.Logger) error {
	cfg, err := pgx.ParseConfig(ownerURL)
	if err != nil {
		return fmt.Errorf("parse database url: %w", err)
	}
	db := stdlib.OpenDB(*cfg)
	defer db.Close()

	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		return fmt.Errorf("read migrations: %w", err)
	}
	results, err := provider.Up(ctx)
	if err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	for _, r := range results {
		log.Info("migration applied", "file", r.Source.Path, "duration", r.Duration)
	}

	if appRole == "" || appRole == cfg.User {
		log.Warn("no separate application role, grants skipped")
		return nil
	}
	return grant(ctx, db, appRole)
}

// grant gives role read and write access to the data and nothing else.
// The journal can only be read and appended to.
func grant(ctx context.Context, db *sql.DB, role string) error {
	r := pgx.Identifier{role}.Sanitize()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin grants: %w", err)
	}
	defer tx.Rollback()

	for _, stmt := range []string{
		"GRANT USAGE ON SCHEMA public TO " + r,
		"GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO " + r,
		"REVOKE UPDATE, DELETE ON audit_log FROM " + r,
		"GRANT EXECUTE ON FUNCTION erase_user(bigint) TO " + r,
		"REVOKE INSERT, UPDATE, DELETE ON goose_db_version FROM " + r,
	} {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("grant %q: %w", stmt, err)
		}
	}
	return tx.Commit()
}
