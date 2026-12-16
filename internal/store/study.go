package store

import (
	"context"
	"fmt"

	"github.com/AllForOne7/BlackTrail/internal/study"
)

// StudyStore reads who did what, for the administrator.
type StudyStore struct{ s *Store }

// NewStudyStore returns a StudyStore.
func NewStudyStore(s *Store) *StudyStore { return &StudyStore{s} }

var _ study.Store = (*StudyStore)(nil)

// The pages are for a class; these limits only keep a broken page from
// reading everything.
const (
	maxSolveRows  = 1000
	maxStudents   = 500
	maxReadingRow = 20000
)

func (s *StudyStore) Solves(ctx context.Context, taskID, userID int64) ([]study.Solve, error) {
	rows, err := s.s.pool.Query(ctx, `
		SELECT u.id, u.handle, u.role, t.id, t.slug, t.title_en, t.title_uk,
		       (count(*) FILTER (WHERE q.archived_at IS NULL))::int,
		       (SELECT count(*) FROM questions x WHERE x.task_id = t.id AND x.archived_at IS NULL)::int,
		       sum(so.points)::int, max(so.solved_at)
		FROM solves so
		JOIN users u ON u.id = so.user_id
		JOIN questions q ON q.id = so.question_id
		JOIN tasks t ON t.id = q.task_id
		WHERE ($1::bigint = 0 OR t.id = $1) AND ($2::bigint = 0 OR u.id = $2)
		GROUP BY u.id, t.id
		ORDER BY max(so.solved_at) DESC, u.id, t.id
		LIMIT $3`, taskID, userID, maxSolveRows)
	if err != nil {
		return nil, fmt.Errorf("listing solves: %w", err)
	}
	defer rows.Close()
	var out []study.Solve
	for rows.Next() {
		var v study.Solve
		if err := rows.Scan(&v.UserID, &v.Handle, &v.Role, &v.TaskID, &v.TaskSlug, &v.TaskTitle.EN, &v.TaskTitle.UK,
			&v.Solved, &v.Questions, &v.Points, &v.At); err != nil {
			return nil, fmt.Errorf("reading a solve: %w", err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *StudyStore) Students(ctx context.Context) ([]study.Student, error) {
	rows, err := s.s.pool.Query(ctx, `
		SELECT id, handle FROM users WHERE role = 'student' AND active
		ORDER BY lower(handle) LIMIT $1`, maxStudents)
	if err != nil {
		return nil, fmt.Errorf("listing students: %w", err)
	}
	defer rows.Close()
	var out []study.Student
	for rows.Next() {
		var v study.Student
		if err := rows.Scan(&v.ID, &v.Handle); err != nil {
			return nil, fmt.Errorf("reading a student: %w", err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *StudyStore) Articles(ctx context.Context) ([]study.Article, error) {
	rows, err := s.s.pool.Query(ctx, `
		SELECT a.id, a.slug, a.title_en, a.title_uk, a.status = 'published'
		FROM articles a LEFT JOIN topics tp ON tp.id = a.topic_id
		ORDER BY tp.track, tp.position, tp.id, a.position, a.id`)
	if err != nil {
		return nil, fmt.Errorf("listing articles for the report: %w", err)
	}
	defer rows.Close()
	var out []study.Article
	for rows.Next() {
		var v study.Article
		if err := rows.Scan(&v.ID, &v.Slug, &v.Title.EN, &v.Title.UK, &v.Published); err != nil {
			return nil, fmt.Errorf("reading an article: %w", err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Readings joins the opened articles with their results. A result without an
// opened page cannot be made through the site, but it is shown all the same.
func (s *StudyStore) Readings(ctx context.Context, userID int64) ([]study.Reading, error) {
	rows, err := s.s.pool.Query(ctx, `
		WITH results AS (
			SELECT user_id, article_id, count(*)::int AS attempts, min(created_at) AS first_try, max(created_at) AS last_try,
			       (array_agg(correct ORDER BY id))[1] AS first_correct, (array_agg(total ORDER BY id))[1] AS first_total,
			       (array_agg(correct ORDER BY correct * 1000 / total DESC, id))[1] AS best_correct,
			       (array_agg(total ORDER BY correct * 1000 / total DESC, id))[1] AS best_total,
			       max(id) AS last_id
			FROM quiz_attempts
			WHERE $1::bigint = 0 OR user_id = $1
			GROUP BY user_id, article_id
		)
		SELECT coalesce(r.user_id, q.user_id), coalesce(r.article_id, q.article_id),
		       coalesce(r.first_at, q.first_try), coalesce(r.last_at, q.last_try), coalesce(q.attempts, 0),
		       coalesce(q.first_correct, 0), coalesce(q.first_total, 0), coalesce(q.best_correct, 0), coalesce(q.best_total, 0),
		       coalesce(l.wrong, '{}')
		FROM (SELECT * FROM article_reads WHERE $1::bigint = 0 OR user_id = $1) r
		FULL JOIN results q ON q.user_id = r.user_id AND q.article_id = r.article_id
		LEFT JOIN quiz_attempts l ON l.id = q.last_id
		LIMIT $2`, userID, maxReadingRow)
	if err != nil {
		return nil, fmt.Errorf("listing readings: %w", err)
	}
	defer rows.Close()
	var out []study.Reading
	for rows.Next() {
		var v study.Reading
		var wrong []int16
		if err := rows.Scan(&v.UserID, &v.ArticleID, &v.FirstAt, &v.LastAt, &v.Attempts,
			&v.First.Correct, &v.First.Total, &v.Best.Correct, &v.Best.Total, &wrong); err != nil {
			return nil, fmt.Errorf("reading a reading: %w", err)
		}
		for _, n := range wrong {
			v.LastWrong = append(v.LastWrong, int(n))
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
