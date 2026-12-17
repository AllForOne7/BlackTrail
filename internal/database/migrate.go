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

	stmts := []string{
		"GRANT USAGE ON SCHEMA public TO " + r,
		// Start from nothing, so that rights given by an older version are taken back.
		"REVOKE ALL ON ALL TABLES IN SCHEMA public FROM " + r,
		"GRANT SELECT ON ALL TABLES IN SCHEMA public TO " + r,
	}
	for _, g := range appGrants {
		stmts = append(stmts, "GRANT "+g.what+" ON "+g.table+" TO "+r)
	}
	stmts = append(stmts, "GRANT EXECUTE ON FUNCTION erase_user(bigint) TO "+r)
	for _, stmt := range stmts {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("grant %q: %w", stmt, err)
		}
	}
	return tx.Commit()
}

// appGrants is what the application does to each table, and nothing more: a
// compromised process cannot write points, cannot rewrite a result or a
// reading, cannot delete a user (that goes through erase_user), and cannot
// touch the audit log or the migration history. A table that is not listed is
// read-only, so a new table needs a line here; the store tests catch a miss.
// Updates are per column for the same reason.
var appGrants = []struct{ what, table string }{
	{"INSERT (handle, password_hash, role, must_change_password)", "users"},
	{"UPDATE (password_hash, must_change_password, role, active, lang, theme, about, group_id, updated_at)", "users"},
	{"INSERT, DELETE", "study_groups"},
	{"UPDATE (name)", "study_groups"},
	{"INSERT, DELETE", "sessions"},
	{"UPDATE (last_seen_at)", "sessions"},
	{"INSERT", "topics"},
	{"UPDATE (track, slug, position, status, title_en, title_uk, description_en, description_uk, updated_at)", "topics"},
	{"INSERT, DELETE", "tasks"},
	{"UPDATE (topic_id, slug, difficulty, status, title_en, title_uk, summary_en, summary_uk, body_en, body_uk, steps_en, steps_uk, connection, updated_at)", "tasks"},
	{"INSERT, DELETE", "questions"},
	{"UPDATE (position, prompt_en, prompt_uk, points, format_hint, archived_at, answer_mac, answer_sealed)", "questions"},
	{"INSERT, DELETE", "hints"},
	{"UPDATE (position, text_en, text_uk)", "hints"},
	{"INSERT", "hint_reveals"},
	{"INSERT, DELETE", "articles"},
	{"UPDATE (topic_id, slug, status, title_en, title_uk, body_en, body_uk, quiz_en, quiz_uk, updated_at)", "articles"},
	{"INSERT, DELETE", "task_articles"},
	{"INSERT, DELETE", "task_files"},
	{"INSERT, DELETE", "article_images"},
	{"INSERT", "solves"},
	{"INSERT, DELETE", "attempts"},
	{"INSERT", "article_reads"},
	{"UPDATE (last_at)", "article_reads"},
	{"INSERT", "quiz_attempts"},
	{"INSERT", "audit_log"},
}
