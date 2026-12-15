package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/AllForOne7/BlackTrail/internal/sweep"
)

const filesUsage = `usage:
  blacktrail admin files check            list stored files that have no record (removes nothing)
  blacktrail admin files clean [--force]  remove those files, when they are older than the waiting period
  blacktrail admin files verify           list records whose file is missing in the storage`

// sweeper is the part of the sweep that the command needs.
type sweeper interface {
	RunAs(ctx context.Context, a sweep.Actor, m sweep.Mode) (sweep.Report, error)
	VerifyAs(ctx context.Context, a sweep.Actor) (sweep.VerifyReport, error)
}

// runFiles runs "admin files check|clean|verify". Everything it prints is
// counts and names of stored files, never their content.
func runFiles(ctx context.Context, sw sweeper, out io.Writer, args []string) error {
	if len(args) == 0 {
		return errors.New(filesUsage)
	}
	cli := sweep.Actor{Handle: actorCLI, CLI: true}
	switch args[0] {
	case "check":
		if len(args) != 1 {
			return errors.New(filesUsage)
		}
		rep, err := sw.RunAs(ctx, cli, sweep.Mode{})
		if err != nil {
			return err
		}
		return printReport(out, rep)
	case "clean":
		force := false
		switch {
		case len(args) == 1:
		case len(args) == 2 && args[1] == "--force":
			force = true
		default:
			return errors.New(filesUsage)
		}
		rep, err := sw.RunAs(ctx, cli, sweep.Mode{Delete: true, Force: force})
		if err != nil {
			return err
		}
		if err := printReport(out, rep); err != nil {
			return err
		}
		if rep.Refused != "" {
			return errors.New("nothing was removed: most of the stored files have no record, which looks like the wrong database or a failed restore; check it, then run again with --force if it is right")
		}
		if rep.Failed > 0 {
			return fmt.Errorf("%d files could not be removed", rep.Failed)
		}
		return nil
	case "verify":
		if len(args) != 1 {
			return errors.New(filesUsage)
		}
		rep, err := sw.VerifyAs(ctx, cli)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "checked %d records\n", rep.Checked)
		for _, p := range rep.Missing {
			fmt.Fprintf(out, "  %s %d: %s (%s)\n", p.Kind, p.ID, p.Reason, p.Key)
		}
		if rep.Truncated {
			fmt.Fprintf(out, "  ... and %d more\n", rep.Count-len(rep.Missing))
		}
		if rep.Count > 0 {
			return fmt.Errorf("%d records have no file in the storage", rep.Count)
		}
		fmt.Fprintln(out, "every record has its file")
		return nil
	}
	return errors.New(filesUsage)
}

func printReport(out io.Writer, r sweep.Report) error {
	if r.Busy {
		_, err := fmt.Fprintln(out, "another sweep is running; nothing was done")
		return err
	}
	mode := "dry run (nothing is removed)"
	if r.Delete {
		mode = "removal"
	}
	fmt.Fprintf(out, "%s\n  in the storage:        %d\n  with a record:         %d\n  too young to judge:    %d\n  not stored files:      %d (never touched)\n  without a record:      %d (%d bytes, %d leftovers of uploads)\n",
		mode, r.Scanned, r.Referenced, r.Young, r.Foreign, r.Orphans, r.OrphanSize, r.StaleTemp)
	for _, o := range r.Listed {
		fmt.Fprintf(out, "    %s  %d bytes  %s\n", o.Name, o.Size, o.ModTime.UTC().Format("2006-01-02 15:04"))
	}
	if r.Delete {
		fmt.Fprintf(out, "  removed: %d (%d bytes), failed: %d\n", r.Removed, r.RemovedSize, r.Failed)
	}
	return nil
}
