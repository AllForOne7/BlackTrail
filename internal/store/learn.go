package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/AllForOne7/BlackTrail/internal/learn"
	"github.com/AllForOne7/BlackTrail/internal/store/dbq"
)

var _ learn.Store = (*Store)(nil)

func (s *Store) PublishedTask(ctx context.Context, slug string) (learn.Task, error) {
	r, err := s.q.PublishedTask(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return learn.Task{}, learn.ErrNotFound
	}
	if err != nil {
		return learn.Task{}, fmt.Errorf("finding a task: %w", err)
	}
	return learn.Task{
		ID: r.ID, Slug: r.Slug, Position: int(r.Position), Difficulty: int(r.Difficulty),
		Title:      learn.Text{EN: r.TitleEn, UK: r.TitleUk},
		Body:       learn.Text{EN: r.BodyEn, UK: r.BodyUk},
		Steps:      learn.Text{EN: r.StepsEn, UK: r.StepsUk},
		Connection: r.Connection, TopicID: r.TopicID.Int64, TopicSlug: r.TopicSlug, Track: r.Track,
		TopicTitle: learn.Text{EN: r.TopicTitleEn, UK: r.TopicTitleUk},
	}, nil
}

func (s *Store) ActiveQuestions(ctx context.Context, taskID int64) ([]learn.Question, error) {
	rows, err := s.q.ActiveQuestions(ctx, taskID)
	if err != nil {
		return nil, fmt.Errorf("listing questions: %w", err)
	}
	out := make([]learn.Question, len(rows))
	for i, r := range rows {
		out[i] = learn.Question{ID: r.ID, Prompt: learn.Text{EN: r.PromptEn, UK: r.PromptUk},
			Points: int(r.Points), FormatHint: r.FormatHint}
	}
	return out, nil
}

func (s *Store) Hints(ctx context.Context, taskID int64) ([]learn.Hint, error) {
	rows, err := s.q.TaskHints(ctx, taskID)
	if err != nil {
		return nil, fmt.Errorf("listing hints: %w", err)
	}
	out := make([]learn.Hint, len(rows))
	for i, r := range rows {
		out[i] = learn.Hint{ID: r.ID, Text: learn.Text{EN: r.TextEn, UK: r.TextUk}}
	}
	return out, nil
}

func (s *Store) Solves(ctx context.Context, userID, taskID int64) ([]learn.Solved, error) {
	rows, err := s.q.UserSolves(ctx, dbq.UserSolvesParams{UserID: userID, TaskID: taskID})
	if err != nil {
		return nil, fmt.Errorf("listing solves: %w", err)
	}
	out := make([]learn.Solved, len(rows))
	for i, r := range rows {
		out[i] = learn.Solved{QuestionID: r.QuestionID, Points: int(r.Points), At: r.SolvedAt}
	}
	return out, nil
}

func (s *Store) RevealedHints(ctx context.Context, userID, taskID int64) ([]int64, error) {
	ids, err := s.q.UserRevealedHints(ctx, dbq.UserRevealedHintsParams{UserID: userID, TaskID: taskID})
	if err != nil {
		return nil, fmt.Errorf("listing opened hints: %w", err)
	}
	return ids, nil
}

func (s *Store) Neighbours(ctx context.Context, t learn.Task) (prev, next *learn.Link, err error) {
	p, err := s.q.PreviousTask(ctx, dbq.PreviousTaskParams{TopicID: pgInt(t.TopicID), Position: int32(t.Position), ID: t.ID})
	switch {
	case err == nil:
		prev = &learn.Link{Slug: p.Slug, Title: learn.Text{EN: p.TitleEn, UK: p.TitleUk}}
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, nil, fmt.Errorf("finding the previous task: %w", err)
	}
	n, err := s.q.NextTask(ctx, dbq.NextTaskParams{TopicID: pgInt(t.TopicID), Position: int32(t.Position), ID: t.ID})
	switch {
	case err == nil:
		next = &learn.Link{Slug: n.Slug, Title: learn.Text{EN: n.TitleEn, UK: n.TitleUk}}
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, nil, fmt.Errorf("finding the next task: %w", err)
	}
	return prev, next, nil
}

func (s *Store) QuestionForCheck(ctx context.Context, questionID int64) (learn.Check, error) {
	r, err := s.q.QuestionForCheck(ctx, questionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return learn.Check{}, learn.ErrNotFound
	}
	if err != nil {
		return learn.Check{}, fmt.Errorf("finding a question: %w", err)
	}
	return learn.Check{QuestionID: r.ID, TaskID: r.TaskID, TaskSlug: r.TaskSlug, Mac: r.AnswerMac}, nil
}

func (s *Store) RecordSolve(ctx context.Context, userID, questionID int64, at time.Time) (int, bool, error) {
	points, err := s.q.InsertSolve(ctx, dbq.InsertSolveParams{UserID: userID, QuestionID: questionID, Now: at})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("recording a solve: %w", err)
	}
	return int(points), true, nil
}

func (s *Store) RecordAttempt(ctx context.Context, userID, questionID int64, at time.Time) error {
	if err := s.q.InsertAttempt(ctx, dbq.InsertAttemptParams{UserID: userID, QuestionID: questionID, Now: at}); err != nil {
		return fmt.Errorf("recording an attempt: %w", err)
	}
	return nil
}

func (s *Store) RevealHint(ctx context.Context, userID, hintID int64, at time.Time) error {
	if err := s.q.InsertHintReveal(ctx, dbq.InsertHintRevealParams{UserID: userID, HintID: hintID, Now: at}); err != nil {
		return fmt.Errorf("opening a hint: %w", err)
	}
	return nil
}

func pgInt(v int64) pgtype.Int8 { return pgtype.Int8{Int64: v, Valid: true} }

func (s *Store) Catalog(ctx context.Context, userID int64) ([]learn.CatalogTask, error) {
	rows, err := s.q.CatalogTasks(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("listing the catalog: %w", err)
	}
	out := make([]learn.CatalogTask, len(rows))
	for i, r := range rows {
		out[i] = learn.CatalogTask{
			Slug: r.Slug, Position: int(r.Position), Difficulty: int(r.Difficulty),
			Title: learn.Text{EN: r.TitleEn, UK: r.TitleUk}, Summary: learn.Text{EN: r.SummaryEn, UK: r.SummaryUk},
			TopicSlug: r.TopicSlug, Track: r.Track, TopicTitle: learn.Text{EN: r.TopicTitleEn, UK: r.TopicTitleUk},
			Questions: int(r.Questions), Points: int(r.Points), Solved: int(r.Solved), Earned: int(r.Earned),
		}
	}
	return out, nil
}
