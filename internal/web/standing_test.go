package web

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/learn"
)

func sampleBoard() learn.Board {
	return learn.Board{Rows: []learn.BoardRow{
		{Rank: 1, ID: 5, Handle: "ada", Points: 300, Solves: 4},
		{Rank: 2, ID: 7, Handle: "olena", Points: 120, Solves: 2},
	}}
}

func sampleProfile() learn.Profile {
	return learn.Profile{
		Account: learn.Account{ID: 7, Handle: "olena", About: "Люблю <b>CTF</b>", Joined: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)},
		Points:  120, Solves: 2, Rank: 2,
		Recent: []learn.RecentSolve{{Slug: "backup", Title: learn.Text{UK: "Забута копія"}, Track: "attack", Points: 100,
			At: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}},
		Tracks: []learn.TrackProgress{
			{Track: "attack", Done: 1, Total: 3, Now: "web", NowTitle: learn.Text{UK: "Веб"}},
			{Track: "defence"},
		},
		Finished: []learn.FinishedTopic{{Slug: "intro", Track: "attack", Title: learn.Text{UK: "Вступ"}}},
	}
}

func TestLeaderboardIsPublicAndMarksTheViewer(t *testing.T) {
	ts := learnServer(&fakeLearn{board: sampleBoard()})
	w := taskGet(ts, "/leaderboard", false)
	if w.Code != http.StatusOK {
		t.Fatalf("guest: status %d", w.Code)
	}
	body := w.Body.String()
	for _, want := range []string{`href="/u/ada"`, `href="/u/olena"`, "<strong>300</strong>"} {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if strings.Contains(body, `aria-current="true"`) {
		t.Error("a guest has no row of their own")
	}
	// The signed-in student is olena (id 7 in the fake session): her row is marked.
	w = taskGet(ts, "/leaderboard", true)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `class="me"`) {
		t.Errorf("the viewer's row must be marked, status %d", w.Code)
	}
}

func TestLeaderboardEmptyAndBroken(t *testing.T) {
	w := taskGet(learnServer(&fakeLearn{}), "/leaderboard", false)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Рейтинг поки порожній") {
		t.Errorf("empty board: status %d", w.Code)
	}
	w = taskGet(learnServer(&fakeLearn{err: http.ErrAbortHandler}), "/leaderboard", false)
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "ErrAbortHandler") {
		t.Errorf("a failure shows a plain error page, got %d", w.Code)
	}
}

func TestPublicProfile(t *testing.T) {
	ts := learnServer(&fakeLearn{profile: sampleProfile()})
	w := taskGet(ts, "/u/olena", false)
	if w.Code != http.StatusOK {
		t.Fatalf("guest: status %d", w.Code)
	}
	body := w.Body.String()
	for _, want := range []string{"olena", "Забута копія", "+100 б.", "2026-09-01", "#2", "Вступ"} {
		if !strings.Contains(body, want) {
			t.Errorf("the profile lacks %q", want)
		}
	}
	if strings.Contains(body, "<b>CTF</b>") || !strings.Contains(body, "&lt;b&gt;CTF&lt;/b&gt;") {
		t.Error("the description must be escaped")
	}
	// The public page is the same for everyone: it has no way to go on and no settings.
	for _, own := range []string{"/me/settings", "Продовжити"} {
		if strings.Contains(body, own) {
			t.Errorf("the public profile must not show %q", own)
		}
	}
	for _, role := range []string{"адмін", "автор"} {
		if strings.Contains(body, role) {
			t.Errorf("the public profile must not name a role (%q)", role)
		}
	}
	if w := taskGet(ts, "/u/nobody", false); w.Code != http.StatusNotFound {
		t.Errorf("unknown nick: status %d", w.Code)
	}
	if w := taskGet(ts, "/u/%00", false); w.Code != http.StatusNotFound {
		t.Errorf("NUL in a nick: status %d", w.Code)
	}
}

func TestCabinetShowsProgressAndTheWayOn(t *testing.T) {
	ts := learnServer(&fakeLearn{profile: sampleProfile()})
	if w := taskGet(ts, "/me", false); w.Code != http.StatusSeeOther {
		t.Fatalf("a guest is sent to sign in, got %d", w.Code)
	}
	w := taskGet(ts, "/me", true)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Error("the cabinet must not be cached")
	}
	body := w.Body.String()
	for _, want := range []string{"120", "#2", "Продовжити: Веб", `href="/topics/web"`, `href="/u/olena"`, `href="/me/settings"`, "Забута копія"} {
		if !strings.Contains(body, want) {
			t.Errorf("the cabinet lacks %q", want)
		}
	}
	if strings.Contains(body, "з’являться тут") {
		t.Error("the placeholder is gone")
	}
}

func TestCabinetWithoutProgressInvitesToStart(t *testing.T) {
	ts := learnServer(&fakeLearn{profile: learn.Profile{Account: learn.Account{Handle: "olena"}}})
	w := taskGet(ts, "/me", true)
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, "Поки що нічого не розв’язано.") || !strings.Contains(body, `href="/tasks"`) {
		t.Errorf("a new student gets an invitation, status %d", w.Code)
	}
	if !strings.Contains(body, "Місце в рейтингу з’явиться") {
		t.Error("a student without points is told how to get a place")
	}
}
