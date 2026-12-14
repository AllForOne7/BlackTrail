package database

import (
	"context"
	"log/slog"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
)

// TestMigrate needs an empty database and a superuser connection in
// BLACKTRAIL_TEST_DATABASE_URL.
func TestMigrate(t *testing.T) {
	ownerURL := os.Getenv("BLACKTRAIL_TEST_DATABASE_URL")
	if ownerURL == "" {
		t.Skip("BLACKTRAIL_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	log := slog.New(slog.DiscardHandler)

	owner, err := pgx.Connect(ctx, ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close(ctx)
	if _, err := owner.Exec(ctx, "CREATE ROLE blacktrail_app_test LOGIN PASSWORD 'app'"); err != nil {
		t.Fatal(err)
	}

	for run := range 2 { // the second run must be a no-op
		if err := Migrate(ctx, ownerURL, "blacktrail_app_test", log); err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
	}

	u, err := url.Parse(ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword("blacktrail_app_test", "app")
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
