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

func (s *Store) MarkArticleOpened(ctx context.Context, userID, articleID int64, at time.Time) error {
	if err := s.q.MarkArticleOpened(ctx, dbq.MarkArticleOpenedParams{UserID: userID, ArticleID: articleID, At: at}); err != nil {
		return fmt.Errorf("remembering an opened article: %w", err)
	}
	return nil
}

func (s *Store) QuizRecord(ctx context.Context, userID, articleID int64) (learn.QuizRecord, error) {
	r, err := s.q.QuizRecord(ctx, dbq.QuizRecordParams{UserID: userID, ArticleID: articleID})
	if errors.Is(err, pgx.ErrNoRows) {
		return learn.QuizRecord{}, nil
	}
	if err != nil {
		return learn.QuizRecord{}, fmt.Errorf("reading the results of a test: %w", err)
	}
	return learn.QuizRecord{Correct: int(r.Correct), Total: int(r.Total), Attempts: int(r.Attempts)}, nil
}

func (s *Store) AddQuizScore(ctx context.Context, sc learn.QuizScore) error {
	wrong := make([]int16, len(sc.Wrong)) // never nil: the column is NOT NULL
	for i, n := range sc.Wrong {
		wrong[i] = int16(n)
	}
	err := s.q.AddQuizAttempt(ctx, dbq.AddQuizAttemptParams{
		UserID: sc.UserID, ArticleID: sc.ArticleID, Correct: int16(sc.Correct), Total: int16(sc.Total), Wrong: wrong, CreatedAt: sc.At,
	})
	if err != nil {
		return fmt.Errorf("keeping the result of a test: %w", err)
	}
	return nil
}

func (s *Store) ArticleList(ctx context.Context, userID int64) ([]learn.ListedArticle, error) {
	rows, err := s.q.ArticleList(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("listing articles: %w", err)
	}
	out := make([]learn.ListedArticle, len(rows))
	for i, r := range rows {
		out[i] = learn.ListedArticle{
			Slug: r.Slug, Title: learn.Text{EN: r.TitleEn, UK: r.TitleUk}, WordsEN: int(r.WordsEn), WordsUK: int(r.WordsUk),
			HasQuiz: r.HasQuiz, TopicSlug: r.TopicSlug, Track: r.Track,
			TopicTitle: learn.Text{EN: r.TopicTitleEn, UK: r.TopicTitleUk}, Opened: r.Opened, Best: int(r.BestPercent),
		}
	}
	return out, nil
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

func (s *Store) TaskFiles(ctx context.Context, taskID int64) ([]learn.File, error) {
	rows, err := s.q.TaskFileList(ctx, taskID)
	if err != nil {
		return nil, fmt.Errorf("listing files: %w", err)
	}
	out := make([]learn.File, len(rows))
	for i, r := range rows {
		out[i] = learn.File{ID: r.ID, Name: r.Name, Size: r.Size}
	}
	return out, nil
}

func (s *Store) FileForDownload(ctx context.Context, slug string, fileID int64) (learn.File, error) {
	r, err := s.q.FileForDownload(ctx, dbq.FileForDownloadParams{Slug: slug, ID: fileID})
	if errors.Is(err, pgx.ErrNoRows) {
		return learn.File{}, learn.ErrNotFound
	}
	if err != nil {
		return learn.File{}, fmt.Errorf("finding a file: %w", err)
	}
	return learn.File{ID: r.ID, Name: r.Name, Size: r.Size, Key: r.StorageKey}, nil
}

func (s *Store) ArticleImageForView(ctx context.Context, slug string, imageID int64) (learn.Image, error) {
	r, err := s.q.ArticleImageForView(ctx, dbq.ArticleImageForViewParams{Slug: slug, ID: imageID})
	if errors.Is(err, pgx.ErrNoRows) {
		return learn.Image{}, learn.ErrNotFound
	}
	if err != nil {
		return learn.Image{}, fmt.Errorf("finding an image: %w", err)
	}
	return learn.Image{ID: r.ID, ContentType: r.ContentType, Size: r.Size, Key: r.StorageKey}, nil
}

func (s *Store) TaskArticles(ctx context.Context, taskID int64) ([]learn.Article, error) {
	rows, err := s.q.TaskArticles(ctx, taskID)
	if err != nil {
		return nil, fmt.Errorf("listing articles of a task: %w", err)
	}
	out := make([]learn.Article, len(rows))
	for i, r := range rows {
		out[i] = learn.Article{Slug: r.Slug, Title: learn.Text{EN: r.TitleEn, UK: r.TitleUk}, Body: learn.Text{EN: r.BodyEn, UK: r.BodyUk}}
	}
	return out, nil
}

func (s *Store) PublishedArticle(ctx context.Context, slug string) (learn.Article, error) {
	r, err := s.q.PublishedArticle(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return learn.Article{}, learn.ErrNotFound
	}
	if err != nil {
		return learn.Article{}, fmt.Errorf("finding an article: %w", err)
	}
	return learn.Article{
		ID: r.ID, Slug: r.Slug, Title: learn.Text{EN: r.TitleEn, UK: r.TitleUk}, Body: learn.Text{EN: r.BodyEn, UK: r.BodyUk},
		Quiz:      learn.Text{EN: r.QuizEn, UK: r.QuizUk},
		TopicSlug: r.TopicSlug, Track: r.Track, TopicTitle: learn.Text{EN: r.TopicTitleEn, UK: r.TopicTitleUk},
	}, nil
}

func (s *Store) ArticleTaskSlugs(ctx context.Context, articleID int64) ([]string, error) {
	slugs, err := s.q.ArticleTaskSlugs(ctx, articleID)
	if err != nil {
		return nil, fmt.Errorf("listing tasks of an article: %w", err)
	}
	return slugs, nil
}

func (s *Store) Topics(ctx context.Context) ([]learn.Topic, error) {
	rows, err := s.q.PublishedTopics(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing topics: %w", err)
	}
	out := make([]learn.Topic, len(rows))
	for i, r := range rows {
		out[i] = learn.Topic{
			Slug: r.Slug, Track: r.Track, Title: learn.Text{EN: r.TitleEn, UK: r.TitleUk},
			Description: learn.Text{EN: r.DescriptionEn, UK: r.DescriptionUk},
		}
	}
	return out, nil
}

func (s *Store) TopicArticles(ctx context.Context) ([]learn.TopicArticle, error) {
	rows, err := s.q.TopicArticles(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing articles of topics: %w", err)
	}
	out := make([]learn.TopicArticle, len(rows))
	for i, r := range rows {
		out[i] = learn.TopicArticle{
			TopicSlug:  r.TopicSlug,
			ArticleRef: learn.ArticleRef{Slug: r.Slug, Title: learn.Text{EN: r.TitleEn, UK: r.TitleUk}, WordsEN: int(r.WordsEn), WordsUK: int(r.WordsUk)},
		}
	}
	return out, nil
}

func (s *Store) Leaderboard(ctx context.Context, limit int) ([]learn.BoardRow, error) {
	rows, err := s.q.Leaderboard(ctx, int32(limit))
	if err != nil {
		return nil, fmt.Errorf("reading the leaderboard: %w", err)
	}
	out := make([]learn.BoardRow, len(rows))
	for i, r := range rows {
		out[i] = learn.BoardRow{ID: r.ID, Handle: r.Handle, Points: int(r.Points), Solves: int(r.Solves), LastAt: r.LastAt}
	}
	return out, nil
}

func (s *Store) Totals(ctx context.Context, userID int64) (points, solves int, err error) {
	r, err := s.q.UserTotals(ctx, userID)
	if err != nil {
		return 0, 0, fmt.Errorf("counting points: %w", err)
	}
	return int(r.Points), int(r.Solves), nil
}

func (s *Store) Rank(ctx context.Context, userID int64) (int, error) {
	n, err := s.q.UserRank(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("finding the place: %w", err)
	}
	return int(n), nil
}

func (s *Store) PublicByHandle(ctx context.Context, handle string) (learn.Account, error) {
	r, err := s.q.ProfileByHandle(ctx, handle)
	if errors.Is(err, pgx.ErrNoRows) {
		return learn.Account{}, learn.ErrNotFound
	}
	if err != nil {
		return learn.Account{}, fmt.Errorf("finding a profile: %w", err)
	}
	return learn.Account{ID: r.ID, Handle: r.Handle, About: r.About, Joined: r.CreatedAt}, nil
}

func (s *Store) PublicByID(ctx context.Context, id int64) (learn.Account, error) {
	r, err := s.q.PublicProfileByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return learn.Account{}, learn.ErrNotFound
	}
	if err != nil {
		return learn.Account{}, fmt.Errorf("finding a profile: %w", err)
	}
	return learn.Account{ID: r.ID, Handle: r.Handle, About: r.About, Joined: r.CreatedAt}, nil
}

func (s *Store) RecentSolves(ctx context.Context, userID int64, limit int) ([]learn.RecentSolve, error) {
	rows, err := s.q.RecentSolves(ctx, dbq.RecentSolvesParams{UserID: userID, MaxRows: int32(limit)})
	if err != nil {
		return nil, fmt.Errorf("listing recent solves: %w", err)
	}
	out := make([]learn.RecentSolve, len(rows))
	for i, r := range rows {
		out[i] = learn.RecentSolve{Slug: r.Slug, Title: learn.Text{EN: r.TitleEn, UK: r.TitleUk},
			Track: r.Track, Points: int(r.Points), At: r.SolvedAt}
	}
	return out, nil
}
