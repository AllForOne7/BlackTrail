package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/AllForOne7/BlackTrail/internal/auth"
	"github.com/AllForOne7/BlackTrail/internal/config"
)

// actorCLI is written to the audit log for what is done from the command line:
// nobody is signed in there.
const actorCLI = "cli"

// staffService is what the admin commands need from the accounts code.
type staffService interface {
	CreateStaff(ctx context.Context, handle, role, actor string) (string, error)
	ResetPassword(ctx context.Context, handle, actor string) (string, error)
}

const adminUsage = `usage:
  blacktrail admin create <handle>   make an administrator with a temporary password
  blacktrail admin reset <handle>    give an account a new temporary password and end its sessions
  blacktrail admin demo              add a demo topic with two tasks, an article and a file to try the platform
  blacktrail admin files check|clean|verify   look at the file storage (see "admin files")`

// runAdmin runs "admin create|reset <handle>". The temporary password goes to
// out, once, and nowhere else: not to the log and not to the database in clear.
func runAdmin(ctx context.Context, svc staffService, out io.Writer, args []string) error {
	if len(args) != 2 {
		return errors.New(adminUsage)
	}
	cmd, handle := args[0], args[1]
	var (
		password string
		err      error
		done     string
	)
	switch cmd {
	case "create":
		password, err = svc.CreateStaff(ctx, handle, "admin", actorCLI)
		done = "Administrator created."
		switch {
		case errors.Is(err, auth.ErrHandleTaken):
			return fmt.Errorf("the handle %q is taken; to give that account a new password use: admin reset", handle)
		case errors.Is(err, auth.ErrHandleInvalid):
			return errors.New("the handle must be 3-32 characters: Latin letters, digits, _ . -")
		}
	case "reset":
		password, err = svc.ResetPassword(ctx, handle, actorCLI)
		done = "Password reset; every session of the account was ended."
		if errors.Is(err, auth.ErrNotFound) {
			return fmt.Errorf("there is no account %q", handle)
		}
	default:
		return errors.New(adminUsage)
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "%s\n  handle:   %s\n  password: %s\nThe password is shown once. It has to be changed at the first sign-in.\n", done, handle, password)
	return err
}

// demoSeeder adds the demo content.
type demoSeeder interface {
	SeedDemo(ctx context.Context, key []byte, dataDir, actor string) (bool, error)
}

// runDemo adds the demo tasks, once.
func runDemo(ctx context.Context, cfg config.Config, seed demoSeeder, out io.Writer) error {
	if len(cfg.AnswerKey) == 0 {
		return errors.New("BLACKTRAIL_ANSWER_KEY is required: the answers are stored under it")
	}
	created, err := seed.SeedDemo(ctx, cfg.AnswerKey, cfg.DataDir, actorCLI)
	if err != nil {
		return err
	}
	if !created {
		_, err = fmt.Fprintln(out, "The demo content is already there.")
		return err
	}
	_, err = fmt.Fprintln(out, "Demo content added: /tasks/demo-forgotten-backup, /tasks/demo-open-directory and /articles/demo-robots-txt.")
	return err
}
