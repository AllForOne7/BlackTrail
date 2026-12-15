package database

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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

	allowed := []string{
		`INSERT INTO users (handle, password_hash, role) VALUES ('boss', '$argon2id$x', 'admin'), ('gone', '$argon2id$x', 'author')`,
		`INSERT INTO audit_log (actor_id, actor_handle, action) SELECT id, handle, 'test' FROM users WHERE handle = 'gone'`,
		`DELETE FROM users WHERE handle = 'gone'`, // the foreign key still clears actor_id
		`SELECT * FROM audit_log`,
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
	} {
		if _, err := app.Exec(ctx, q); err == nil {
			t.Errorf("must be refused: %s", q)
		}
	}
}
