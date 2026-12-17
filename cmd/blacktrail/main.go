// Command blacktrail runs the platform.
//
//	blacktrail serve        start the web server
//	blacktrail migrate      apply the schema migrations
//	blacktrail healthcheck  exit 0 when the local server answers
//	blacktrail admin ...    create an administrator or reset a password
package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AllForOne7/BlackTrail/internal/attempts"
	"github.com/AllForOne7/BlackTrail/internal/audit"
	"github.com/AllForOne7/BlackTrail/internal/auth"
	"github.com/AllForOne7/BlackTrail/internal/config"
	"github.com/AllForOne7/BlackTrail/internal/database"
	"github.com/AllForOne7/BlackTrail/internal/editor"
	"github.com/AllForOne7/BlackTrail/internal/files"
	"github.com/AllForOne7/BlackTrail/internal/groups"
	"github.com/AllForOne7/BlackTrail/internal/learn"
	"github.com/AllForOne7/BlackTrail/internal/library"
	"github.com/AllForOne7/BlackTrail/internal/people"
	"github.com/AllForOne7/BlackTrail/internal/store"
	"github.com/AllForOne7/BlackTrail/internal/study"
	"github.com/AllForOne7/BlackTrail/internal/sweep"
	"github.com/AllForOne7/BlackTrail/internal/tlscert"
	"github.com/AllForOne7/BlackTrail/internal/upkeep"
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
	if len(args) == 0 {
		return errors.New("usage: blacktrail serve|migrate|healthcheck|admin")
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

	if args[0] != "admin" && len(args) != 1 {
		return errors.New("usage: blacktrail serve|migrate|healthcheck|admin")
	}
	switch args[0] {
	case "serve":
		return serve(ctx, cfg, log)
	case "migrate":
		return migrate(ctx, cfg, log)
	case "admin":
		return admin(ctx, cfg, log, args[1:])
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
	// Without the key no answer can be checked, so the server does not start half-working.
	if len(cfg.AnswerKey) == 0 {
		return errors.New("BLACKTRAIL_ANSWER_KEY is required: 64 hexadecimal characters")
	}
	// The pool connects on first use: a database that is still starting shows
	// up in /readyz instead of stopping the process.
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("database pool: %w", err)
	}
	defer pool.Close()

	// An update without its migrations would start and then fail page by page.
	// Only a database that answers and is behind stops the start.
	check, done := context.WithTimeout(ctx, 3*time.Second)
	err = database.CheckSchema(check, pool)
	done()
	if errors.Is(err, database.ErrSchemaBehind) {
		return err
	}

	if !cfg.CookieSecure {
		log.Warn("session cookies are not marked Secure: use this only on a local machine, never on a public site")
	}
	accounts, err := newAccounts(cfg, pool, log)
	if err != nil {
		return err
	}
	go accounts.Maintain(ctx, time.Hour)
	st := store.New(pool)
	sw := newSweep(cfg, pool, log)
	jobs := []upkeep.Job{
		{Name: "purge wrong answers", Every: 6 * time.Hour, Run: func(ctx context.Context) (string, error) {
			n, err := st.PurgeAttempts(ctx, time.Now().Add(-attempts.Retention))
			return fmt.Sprintf("removed %d rows older than %d days", n, int(attempts.Retention.Hours()/24)), err
		}},
	}
	if cfg.OrphanCleanup != "off" {
		jobs = append(jobs, upkeep.Job{Name: "sweep the file storage", Every: 24 * time.Hour, Run: func(ctx context.Context) (string, error) {
			// "report" only looks; the counts go to the log either way.
			rep, err := sw.Run(ctx, sweep.Mode{Delete: cfg.OrphanCleanup == "delete"})
			return fmt.Sprintf("orphans %d, removed %d, refused %q", rep.Orphans, rep.Removed, rep.Refused), err
		}})
	}
	go upkeep.Run(ctx, log, time.Minute, jobs...)

	srv := &http.Server{
		Addr: cfg.Addr,
		Handler: web.NewHandler(web.Options{
			Log: log, DB: readiness{pool}, Auth: accounts,
			Learn:        learn.NewService(learn.Options{Store: store.New(pool), Key: cfg.AnswerKey}),
			Files:        files.New(cfg.DataDir),
			Editor:       editor.NewService(editor.Options{Store: store.NewEditorStore(store.New(pool)), Key: cfg.AnswerKey}),
			Sweep:        sw,
			Library:      library.NewService(store.NewLibraryStore(store.New(pool))),
			Stats:        attempts.NewService(store.NewAttemptsStore(store.New(pool))),
			Journal:      audit.NewService(store.NewAuditStore(store.New(pool))),
			Study:        study.NewService(store.NewStudyStore(store.New(pool))),
			People:       people.NewService(people.Options{Store: store.NewPeopleStore(store.New(pool)), Creds: accounts}),
			Groups:       groups.NewService(store.NewGroupStore(store.New(pool))),
			CookieSecure: cfg.CookieSecure, TrustedProxies: cfg.TrustedProxies,
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    32 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	cert, err := serverCertificate(cfg, log)
	if err != nil {
		return err
	}
	if cert != nil {
		srv.TLSConfig = tlscert.Config(*cert)
	}

	failed := make(chan error, 1)
	go func() {
		if cert != nil {
			failed <- srv.ListenAndServeTLS("", "")
			return
		}
		failed <- srv.ListenAndServe()
	}()
	log.Info("listening", "addr", cfg.Addr, "tls", cfg.TLS != "")

	select {
	case err := <-failed:
		return fmt.Errorf("listen: %w", err)
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdown)
}

// readiness is what /readyz asks: the database answers and has the schema of
// this build.
type readiness struct{ pool *pgxpool.Pool }

func (r readiness) Ping(ctx context.Context) error { return database.CheckSchema(ctx, r.pool) }

// admin opens the database for one command and runs it.
func admin(ctx context.Context, cfg config.Config, log *slog.Logger, args []string) error {
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("database pool: %w", err)
	}
	defer pool.Close()
	if len(args) == 1 && args[0] == "demo" {
		return runDemo(ctx, cfg, store.New(pool), os.Stdout)
	}
	if len(args) >= 1 && args[0] == "files" {
		return runFiles(ctx, newSweep(cfg, pool, log), os.Stdout, args[1:])
	}
	// One hash at a time is enough for a person at a keyboard.
	cfg.HashConcurrency = 1
	svc, err := newAccounts(cfg, pool, log)
	if err != nil {
		return err
	}
	return runAdmin(ctx, svc, os.Stdout, args)
}

// newSweep assembles the check of the file storage.
func newSweep(cfg config.Config, pool *pgxpool.Pool, log *slog.Logger) *sweep.Service {
	return sweep.NewService(sweep.Options{Disk: files.New(cfg.DataDir), Store: store.NewSweepStore(store.New(pool)), Log: log, MinAge: cfg.OrphanMinAge})
}

// newAccounts assembles the sign-in code. Hashing is the costliest thing the
// server does, so at most a few passwords are hashed at once and the rest
// wait a short time or are turned away.
func newAccounts(cfg config.Config, pool *pgxpool.Pool, log *slog.Logger) (*auth.Service, error) {
	slots := cfg.HashConcurrency
	if slots == 0 {
		slots = min(runtime.NumCPU(), 4)
	}
	hasher, err := auth.NewHasher(auth.DefaultParams, slots, 200, 10*time.Second)
	if err != nil {
		return nil, fmt.Errorf("password hasher: %w", err)
	}
	limits := auth.DefaultLimits
	limits.LoginPairPerMinute = cfg.LoginPerMinute
	limits.LoginAddrPerMinute = cfg.LoginAddrPerMinute
	limits.RegisterPerHour = cfg.RegisterPerHour
	limits.RegisterBurst = cfg.RegisterBurst
	return auth.NewService(auth.Options{
		Store: store.New(pool), Hasher: hasher, Policy: auth.DefaultSessionPolicy, Limits: limits, Log: log,
		DeviceKey:          deviceKey(cfg.AnswerKey),
		RegistrationClosed: cfg.RegistrationClosed,
		RegistrationCode:   cfg.RegistrationCode,
	}), nil
}

// deviceKey derives the key of the device tokens from the answer key, so that
// they outlive a restart. Without an answer key the service makes its own.
func deviceKey(answers []byte) []byte {
	if len(answers) == 0 {
		return nil
	}
	m := hmac.New(sha256.New, answers)
	m.Write([]byte("bt-device-v1"))
	return m.Sum(nil)
}

// serverCertificate returns the certificate the server speaks HTTPS with, or nil
// when it speaks plain HTTP. The fingerprint is logged, so that a person can
// compare it with what the browser shows before trusting a self-made certificate.
func serverCertificate(cfg config.Config, log *slog.Logger) (*tls.Certificate, error) {
	var (
		cert tls.Certificate
		fp   string
		err  error
	)
	switch cfg.TLS {
	case "":
		return nil, nil
	case "selfsigned":
		cert, fp, err = tlscert.SelfSigned(filepath.Join(cfg.DataDir, "tls"), cfg.TLSHosts, time.Now())
	case "files":
		cert, fp, err = tlscert.FromFiles(cfg.TLSCertFile, cfg.TLSKeyFile)
	}
	if err != nil {
		return nil, fmt.Errorf("certificate: %w", err)
	}
	log.Info("https certificate", "mode", cfg.TLS, "sha256", fp)
	return &cert, nil
}

func healthcheck(addr string) error {
	if addr == "" {
		addr = ":8000"
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	scheme := "http"
	client := http.Client{Timeout: 3 * time.Second}
	if os.Getenv("BLACKTRAIL_TLS") != "" {
		// The address is the machine's own; the certificate names the public one.
		scheme = "https"
		client.Transport = &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	}
	res, err := client.Get(scheme + "://127.0.0.1:" + port + "/healthz")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("healthz answered %d", res.StatusCode)
	}
	return nil
}
