// Command blacktrail runs the platform.
//
//	blacktrail serve        start the web server
//	blacktrail migrate      apply the schema migrations
//	blacktrail healthcheck  exit 0 when the local server answers
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AllForOne7/BlackTrail/internal/config"
	"github.com/AllForOne7/BlackTrail/internal/database"
	"github.com/AllForOne7/BlackTrail/internal/web"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(os.Args[1:], log); err != nil {
		log.Error("stopped", "error", err)
		os.Exit(1)
	}
}

func run(args []string, log *slog.Logger) error {
	if len(args) != 1 {
		return errors.New("usage: blacktrail serve|migrate|healthcheck")
	}
	// The health check runs inside the container and needs only the port.
	if args[0] == "healthcheck" {
		return healthcheck(os.Getenv("BLACKTRAIL_ADDR"))
	}
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch args[0] {
	case "serve":
		return serve(ctx, cfg, log)
	case "migrate":
		return migrate(ctx, cfg, log)
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func migrate(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	if cfg.MigrateDatabaseURL == "" {
		return errors.New("BLACKTRAIL_MIGRATE_DATABASE_URL is required to migrate")
	}
	app, err := url.Parse(cfg.DatabaseURL)
	if err != nil {
		// The parse error would repeat the password.
		return errors.New("BLACKTRAIL_DATABASE_URL is not a valid URL")
	}
	return database.Migrate(ctx, cfg.MigrateDatabaseURL, app.User.Username(), log)
}

func serve(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	// The pool connects on first use: a database that is still starting shows
	// up in /readyz instead of stopping the process.
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("database pool: %w", err)
	}
	defer pool.Close()

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           web.NewHandler(web.Options{Log: log, DB: pool, CookieSecure: cfg.CookieSecure}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    32 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	log.Info("listening", "addr", cfg.Addr)

	select {
	case err := <-failed:
		return fmt.Errorf("listen: %w", err)
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdown)
}

func healthcheck(addr string) error {
	if addr == "" {
		addr = ":8000"
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	client := http.Client{Timeout: 3 * time.Second}
	res, err := client.Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("healthz answered %d", res.StatusCode)
	}
	return nil
}
