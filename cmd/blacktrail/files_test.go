package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/sweep"
)

type fakeSweeper struct {
	rep    sweep.Report
	ver    sweep.VerifyReport
	mode   sweep.Mode
	actor  sweep.Actor
	called int
}

func (f *fakeSweeper) RunAs(_ context.Context, a sweep.Actor, m sweep.Mode) (sweep.Report, error) {
	f.called++
	f.actor, f.mode = a, m
	f.rep.Delete = m.Delete
	return f.rep, nil
}
func (f *fakeSweeper) VerifyAs(_ context.Context, a sweep.Actor) (sweep.VerifyReport, error) {
	f.called++
	f.actor = a
	return f.ver, nil
}

func TestFilesCommands(t *testing.T) {
	fs := &fakeSweeper{rep: sweep.Report{Scanned: 5, Referenced: 3, Orphans: 2, OrphanSize: 20,
		Listed: []sweep.Orphan{{Name: strings.Repeat("a", 32), Size: 10, ModTime: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}}}}
	var out bytes.Buffer
	if err := runFiles(context.Background(), fs, &out, []string{"check"}); err != nil {
		t.Fatal(err)
	}
	if fs.mode.Delete || !fs.actor.CLI || !strings.Contains(out.String(), "dry run") || !strings.Contains(out.String(), strings.Repeat("a", 32)) {
		t.Errorf("check: %+v %q", fs.mode, out.String())
	}
	out.Reset()
	fs.rep.Removed, fs.rep.RemovedSize = 2, 20
	if err := runFiles(context.Background(), fs, &out, []string{"clean"}); err != nil || !fs.mode.Delete || fs.mode.Force || !strings.Contains(out.String(), "removed: 2") {
		t.Errorf("clean: %v %+v %q", err, fs.mode, out.String())
	}
	if err := runFiles(context.Background(), fs, &out, []string{"clean", "--force"}); err != nil || !fs.mode.Force {
		t.Errorf("forced: %v %+v", err, fs.mode)
	}
	// A refused run is an error, so a script notices.
	fs.rep.Refused = sweep.RefusedSuspicious
	if err := runFiles(context.Background(), fs, &out, []string{"clean"}); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Errorf("refused: %v", err)
	}
	fs.rep = sweep.Report{Failed: 1}
	if err := runFiles(context.Background(), fs, &out, []string{"clean"}); err == nil {
		t.Error("a failed removal is not an error")
	}
	// Verify.
	out.Reset()
	fs.ver = sweep.VerifyReport{Checked: 4}
	if err := runFiles(context.Background(), fs, &out, []string{"verify"}); err != nil || !strings.Contains(out.String(), "every record has its file") {
		t.Errorf("verify ok: %v %q", err, out.String())
	}
	fs.ver = sweep.VerifyReport{Checked: 4, Count: 1, Missing: []sweep.Problem{{Ref: sweep.Ref{Kind: "file", ID: 3, Key: "k"}, Reason: "missing"}}}
	out.Reset()
	if err := runFiles(context.Background(), fs, &out, []string{"verify"}); err == nil || !strings.Contains(out.String(), "file 3: missing") {
		t.Errorf("verify problem: %v %q", err, out.String())
	}
	// Usage errors reach nothing.
	n := fs.called
	for _, args := range [][]string{nil, {"bogus"}, {"check", "x"}, {"clean", "--yes"}, {"clean", "--force", "x"}, {"verify", "x"}} {
		if err := runFiles(context.Background(), fs, &out, args); err == nil || !strings.Contains(err.Error(), "usage") {
			t.Errorf("%v: %v", args, err)
		}
	}
	if fs.called != n {
		t.Error("a bad command reached the sweep")
	}
}
