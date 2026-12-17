package database

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
)

// TestMigrate needs a superuser connection in BLACKTRAIL_TEST_DATABASE_URL. It
// works in a database and a role of its own, made for the test and removed
// after it, so it can run again on the same server.
func TestMigrate(t *testing.T) {
	super := os.Getenv("BLACKTRAIL_TEST_DATABASE_URL")
	if super == "" {
		t.Skip("BLACKTRAIL_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	log := slog.New(slog.DiscardHandler)

	raw := make([]byte, 4)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	dbName, role := "bt_migrate_"+hex.EncodeToString(raw), "bt_migrate_app_"+hex.EncodeToString(raw)

	admin, err := pgx.Connect(ctx, super)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"CREATE DATABASE " + dbName, "CREATE ROLE " + role + " LOGIN PASSWORD 'app'"} {
		if _, err := admin.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+dbName+" WITH (FORCE)")
		_, _ = admin.Exec(ctx, "DROP ROLE IF EXISTS "+role)
		admin.Close(ctx)
	})
	su, err := url.Parse(super)
	if err != nil {
		t.Fatal(err)
	}
	su.Path = "/" + dbName
	ownerURL := su.String()

	for run := range 2 { // the second run must be a no-op
		if err := Migrate(ctx, ownerURL, role, log); err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
	}

	u, err := url.Parse(ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(role, "app")
	app, err := pgx.Connect(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close(ctx)

	// The application role can see which migrations are in, and a database
	// behind the build is told apart.
	if err := CheckSchema(ctx, app); err != nil {
		t.Errorf("a migrated database: %v", err)
	}
	owner, err := pgx.Connect(ctx, ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close(ctx)
	for _, q := range []string{
		`DELETE FROM goose_db_version WHERE version_id = (SELECT max(version_id) FROM goose_db_version)`,
		`ALTER TABLE goose_db_version RENAME TO goose_db_version_away`,
	} {
		tx, err := owner.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
		if err := CheckSchema(ctx, tx); !errors.Is(err, ErrSchemaBehind) {
			t.Errorf("after %q: %v, want ErrSchemaBehind", q, err)
		}
		if err := tx.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
	}

	allowed := []string{
		`INSERT INTO users (handle, password_hash, role) VALUES ('boss', '$argon2id$x', 'admin'), ('gone', '$argon2id$x', 'author')`,
		`INSERT INTO audit_log (actor_id, actor_handle, action) SELECT id, handle, 'test' FROM users WHERE handle = 'gone'`,
		`SELECT erase_user(id) FROM users WHERE handle = 'gone'`, // the foreign key still clears actor_id
		`SELECT * FROM audit_log`,
		`INSERT INTO study_groups (name) VALUES ('KN-21')`,
		`UPDATE study_groups SET name = 'KN-22'`,
		`UPDATE users SET group_id = (SELECT id FROM study_groups LIMIT 1) WHERE handle = 'boss'`,
		`DELETE FROM study_groups`,
	}
	for _, q := range allowed {
		if _, err := app.Exec(ctx, q); err != nil {
			t.Errorf("must be allowed: %s: %v", q, err)
		}
	}
	for _, q := range []string{
		`UPDATE audit_log SET action = 'forged'`,
		`DELETE FROM audit_log`,
		`DROP TABLE users`,
		`ALTER TABLE users DISABLE TRIGGER users_keep_last_admin`,
		`DELETE FROM goose_db_version`,
		`UPDATE users SET role = 'student' WHERE handle = 'boss'`,
		// Not what the application does: refused, whatever the code says.
		`DELETE FROM users`,
		`UPDATE users SET handle = 'x'`,
		`UPDATE solves SET points = 1`,
		`DELETE FROM solves`,
		`UPDATE quiz_attempts SET correct = 1`,
		`DELETE FROM quiz_attempts`,
		`DELETE FROM article_reads`,
		`DELETE FROM hint_reveals`,
		`DELETE FROM topics`,
		`UPDATE tasks SET author_id = 1`,
		`UPDATE questions SET task_id = 1`,
		`UPDATE study_groups SET created_at = now()`,
	} {
		if _, err := app.Exec(ctx, q); err == nil {
			t.Errorf("must be refused: %s", q)
		}
	}
}
