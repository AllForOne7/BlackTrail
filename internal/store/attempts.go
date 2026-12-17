package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/AllForOne7/BlackTrail/internal/attempts"
	"github.com/AllForOne7/BlackTrail/internal/localtime"
)

// AttemptsStore counts wrong answers. The table holds the fact of a wrong
// answer only: who, which question, when. There is no text to read.
type AttemptsStore struct{ *Store }

// NewAttemptsStore returns the counter on the same connections.
func NewAttemptsStore(s *Store) *AttemptsStore { return &AttemptsStore{s} }

var _ attempts.Store = (*AttemptsStore)(nil)

// selection builds the shared part of the queries: the period, the task, the
// person and the owner of the tasks. userID -1 selects nobody.
func selection(f attempts.Filter, owner, userID int64) (string, []any) {
	args := []any{f.From, f.To}
	where := []string{`a.created_at >= $1`, `a.created_at < $2`}
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	if owner != 0 {
		where = append(where, `t.author_id = `+arg(owner))
	}
	if f.TaskID > 0 {
		where = append(where, `t.id = `+arg(f.TaskID))
	}
	if userID != 0 {
		where = append(where, `a.user_id = `+arg(userID))
	}
	return ` FROM attempts a JOIN questions q ON q.id = a.question_id JOIN tasks t ON t.id = q.task_id WHERE ` + strings.Join(where, " AND "), args
}

func (s *AttemptsStore) Summary(ctx context.Context, f attempts.Filter, owner, userID int64) (attempts.Summary, error) {
	from, args := selection(f, owner, userID)
	var out attempts.Summary
	err := s.pool.QueryRow(ctx, `SELECT count(*)::int, count(DISTINCT a.user_id)::int, count(DISTINCT t.id)::int`+from, args...).
		Scan(&out.Attempts, &out.Users, &out.Tasks)
	if err != nil {
		return out, fmt.Errorf("summing wrong answers: %w", err)
	}
	return out, nil
}

var questionOrder = map[string]string{
	attempts.SortAttempts: `attempts DESC, users DESC`,
	attempts.SortUsers:    `users DESC, attempts DESC`,
	attempts.SortLast:     `last DESC`,
	attempts.SortSolves:   `solves DESC, attempts DESC`,
}

func (s *AttemptsStore) Questions(ctx context.Context, f attempts.Filter, owner, userID int64, limit, offset int) ([]attempts.QuestionRow, int, error) {
	from, args := selection(f, owner, userID)
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(DISTINCT q.id)::int`+from, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting questions: %w", err)
	}
	order := questionOrder[f.Sort]
	if order == "" {
		order = questionOrder[attempts.SortAttempts]
	}
	args = append(args, limit, offset)
	n := len(args)
	rows, err := s.pool.Query(ctx, `
		SELECT q.id, q.prompt_en, q.prompt_uk, t.id, t.slug, t.title_en, t.title_uk,
		       (SELECT count(*) FROM questions p WHERE p.task_id = q.task_id AND p.archived_at IS NULL AND (p.position, p.id) <= (q.position, q.id))::int,
		       count(*)::int AS attempts, count(DISTINCT a.user_id)::int AS users, max(a.created_at) AS last,
		       (SELECT count(*) FROM solves v WHERE v.question_id = q.id AND v.solved_at >= $1 AND v.solved_at < $2)::int AS solves`+
		from+` GROUP BY q.id, q.task_id, q.position, t.id ORDER BY `+order+`, q.id
		LIMIT $`+strconv.Itoa(n-1)+` OFFSET $`+strconv.Itoa(n), args...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing questions: %w", err)
	}
	defer rows.Close()
	var out []attempts.QuestionRow
	for rows.Next() {
		var r attempts.QuestionRow
		if err := rows.Scan(&r.QuestionID, &r.Prompt.EN, &r.Prompt.UK, &r.TaskID, &r.TaskSlug, &r.TaskTitle.EN, &r.TaskTitle.UK,
			&r.Number, &r.Attempts, &r.Users, &r.Last, &r.Solves); err != nil {
			return nil, 0, err
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

func (s *AttemptsStore) Days(ctx context.Context, f attempts.Filter, owner, userID int64) ([]attempts.Day, error) {
	from, args := selection(f, owner, userID)
	rows, err := s.pool.Query(ctx, `
		SELECT (a.created_at AT TIME ZONE '`+localtime.Name+`')::date, count(*)::int, count(DISTINCT a.user_id)::int`+from+`
		GROUP BY 1 ORDER BY 1`, args...)
	if err != nil {
		return nil, fmt.Errorf("counting by day: %w", err)
	}
	defer rows.Close()
	var out []attempts.Day
	for rows.Next() {
		var d attempts.Day
		if err := rows.Scan(&d.Date, &d.Attempts, &d.Users); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *AttemptsStore) TopUsers(ctx context.Context, f attempts.Filter, owner int64, n int) ([]attempts.UserRow, error) {
	from, args := selection(f, owner, 0)
	from = strings.Replace(from, " WHERE ", " JOIN users u ON u.id = a.user_id WHERE ", 1)
	args = append(args, n)
	rows, err := s.pool.Query(ctx, `
		SELECT u.id, u.handle, count(*)::int AS c, count(DISTINCT a.question_id)::int`+
		from+` GROUP BY u.id ORDER BY c DESC, u.id LIMIT $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return nil, fmt.Errorf("listing people: %w", err)
	}
	defer rows.Close()
	var out []attempts.UserRow
	for rows.Next() {
		var r attempts.UserRow
		if err := rows.Scan(&r.ID, &r.Handle, &r.Attempts, &r.Questions); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *AttemptsStore) UserID(ctx context.Context, handle string) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `SELECT id FROM users WHERE lower(handle) = lower($1)`, handle).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, attempts.ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("finding a person: %w", err)
	}
	return id, nil
}

func (s *AttemptsStore) TaskChoices(ctx context.Context, owner int64) ([]attempts.TaskChoice, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT t.id, t.slug, t.title_en, t.title_uk FROM tasks t
		WHERE ($1::bigint = 0 OR t.author_id = $1) AND EXISTS (SELECT 1 FROM questions q JOIN attempts a ON a.question_id = q.id WHERE q.task_id = t.id)
		ORDER BY t.title_uk, t.title_en, t.id LIMIT 500`, owner)
	if err != nil {
		return nil, fmt.Errorf("listing tasks: %w", err)
	}
	defer rows.Close()
	var out []attempts.TaskChoice
	for rows.Next() {
		var c attempts.TaskChoice
		if err := rows.Scan(&c.ID, &c.Slug, &c.Title.EN, &c.Title.UK); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// PurgeAttempts deletes wrong answers older than the retention and says how many.
func (s *Store) PurgeAttempts(ctx context.Context, before time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM attempts WHERE created_at < $1`, before)
	if err != nil {
		return 0, fmt.Errorf("purging attempts: %w", err)
	}
	return tag.RowsAffected(), nil
}
