package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/AllForOne7/BlackTrail/internal/auth"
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
  blacktrail admin reset <handle>    give an account a new temporary password and end its sessions`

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
