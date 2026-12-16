package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/AllForOne7/BlackTrail/internal/editor"
)

// The queries of the editor are written here and not in queries/*.sql: they are
// built from several steps in one transaction, and the lists take a variable
// number of filters.

// EditorStore is the storage of the editor. It is a separate type because it
// shares names with the reading side (Topics, Task) and answers other questions.
type EditorStore struct{ *Store }

// NewEditorStore returns the storage of the editor on the same connections.
func NewEditorStore(s *Store) *EditorStore { return &EditorStore{s} }

var _ editor.Store = (*EditorStore)(nil)

// querier is what both the pool and a transaction can do.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// withTx runs f in a transaction at READ COMMITTED.
func (s *Store) withTx(ctx context.Context, f func(pgx.Tx) error) error {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return err
	}
	if err := f(tx); err != nil {
		_ = tx.Rollback(ctx)
		return err
	}
	return tx.Commit(ctx)
}

func writeAudit(ctx context.Context, q querier, a editor.Actor, au editor.Audit, targetID int64) error {
	details, err := json.Marshal(au.Details)
	if err != nil {
		return err
	}
	var actor any
	if a.ID != 0 {
		actor = a.ID
	}
	_, err = q.Exec(ctx, `
		INSERT INTO audit_log (actor_id, actor_handle, action, target_type, target_id, details)
		VALUES ($1, $2, $3, $4, $5, $6)`, actor, a.Handle, au.Action, au.TargetType, targetID, details)
	return err
}

func nullable(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

func uniqueViolation(err error, constraint string) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == constraint
}

func (s *EditorStore) Overview(ctx context.Context, owner int64) (editor.Overview, error) {
	var o editor.Overview
	count := func(table string) (map[string]int, error) {
		rows, err := s.pool.Query(ctx, `SELECT status, count(*) FROM `+table+` WHERE $1::bigint = 0 OR author_id = $1 GROUP BY status`, owner)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := map[string]int{}
		for rows.Next() {
			var st string
			var n int
			if err := rows.Scan(&st, &n); err != nil {
				return nil, err
			}
			out[st] = n
		}
		return out, rows.Err()
	}
	topics, err := count("topics")
	if err != nil {
		return o, fmt.Errorf("counting topics: %w", err)
	}
	tasks, err := count("tasks")
	if err != nil {
		return o, fmt.Errorf("counting tasks: %w", err)
	}
	articles, err := count("articles")
	if err != nil {
		return o, fmt.Errorf("counting articles: %w", err)
	}
	o.ArticlesDraft, o.ArticlesPublished = articles["draft"], articles["published"]
	o.TopicsDraft, o.TopicsPublished = topics["draft"], topics["published"]
	o.TasksDraft, o.TasksPublished, o.TasksArchived = tasks["draft"], tasks["published"], tasks["archived"]

	if o.Recent, _, err = s.Tasks(ctx, editor.TaskFilter{}, owner, 6, 0); err != nil {
		return o, err
	}
	var noEN, emptyTopics int
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM tasks
		WHERE status <> 'archived' AND (title_en = '' OR body_en = '') AND ($1::bigint = 0 OR author_id = $1)`, owner).Scan(&noEN); err != nil {
		return o, fmt.Errorf("counting tasks without a translation: %w", err)
	}
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM topics t
		WHERE t.status = 'published' AND ($1::bigint = 0 OR t.author_id = $1)
		  AND NOT EXISTS (SELECT 1 FROM tasks k WHERE k.topic_id = t.id AND k.status = 'published')`, owner).Scan(&emptyTopics); err != nil {
		return o, fmt.Errorf("counting empty topics: %w", err)
	}
	if noEN > 0 {
		o.Attention = append(o.Attention, editor.Note{Key: "ed.note.noen", N: noEN})
	}
	if emptyTopics > 0 {
		o.Attention = append(o.Attention, editor.Note{Key: "ed.note.emptytopic", N: emptyTopics})
	}
	return o, nil
}

const topicColumns = `t.id, t.track, t.slug, t.position, t.status, coalesce(t.author_id, 0), coalesce(u.handle, ''),
	t.title_en, t.title_uk, t.description_en, t.description_uk, t.updated_at,
	(SELECT count(*) FROM tasks k WHERE k.topic_id = t.id AND k.status <> 'archived'),
	(SELECT count(*) FROM articles a WHERE a.topic_id = t.id)`

func scanTopic(row pgx.Row) (editor.Topic, error) {
	var t editor.Topic
	err := row.Scan(&t.ID, &t.Track, &t.Slug, &t.Position, &t.Status, &t.AuthorID, &t.AuthorHandle,
		&t.Title.EN, &t.Title.UK, &t.Description.EN, &t.Description.UK, &t.UpdatedAt, &t.Tasks, &t.Articles)
	return t, err
}

func loadTopic(ctx context.Context, q querier, id int64) (editor.Topic, error) {
	t, err := scanTopic(q.QueryRow(ctx, `SELECT `+topicColumns+` FROM topics t LEFT JOIN users u ON u.id = t.author_id WHERE t.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return t, editor.ErrNotFound
	}
	return t, err
}

func (s *EditorStore) topicList(ctx context.Context, where string, owner int64) ([]editor.Topic, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+topicColumns+` FROM topics t LEFT JOIN users u ON u.id = t.author_id
		WHERE `+where+` ORDER BY t.track, t.position, t.id`, owner)
	if err != nil {
		return nil, fmt.Errorf("listing topics: %w", err)
	}
	defer rows.Close()
	var out []editor.Topic
	for rows.Next() {
		t, err := scanTopic(rows)
		if err != nil {
			return nil, fmt.Errorf("reading a topic: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *EditorStore) Topics(ctx context.Context, owner int64) ([]editor.Topic, error) {
	return s.topicList(ctx, `$1::bigint = 0 OR t.author_id = $1`, owner)
}

func (s *EditorStore) TopicOptions(ctx context.Context, owner int64) ([]editor.Topic, error) {
	return s.topicList(ctx, `$1::bigint = 0 OR t.status = 'published' OR t.author_id = $1`, owner)
}

func (s *EditorStore) Topic(ctx context.Context, id int64) (editor.Topic, error) {
	t, err := loadTopic(ctx, s.pool, id)
	if err != nil && !errors.Is(err, editor.ErrNotFound) {
		return t, fmt.Errorf("finding a topic: %w", err)
	}
	return t, err
}

func (s *EditorStore) SaveTopic(ctx context.Context, t editor.Topic, expected time.Time, a editor.Actor, au editor.Audit) (editor.Topic, error) {
	var out editor.Topic
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		id := t.ID
		if id == 0 {
			err := tx.QueryRow(ctx, `
				INSERT INTO topics (track, slug, position, status, author_id, title_en, title_uk, description_en, description_uk)
				VALUES ($1, $2, (SELECT coalesce(max(position), 0) + 1 FROM topics WHERE track = $1), $3, $4, $5, $6, $7, $8)
				RETURNING id`,
				t.Track, t.Slug, t.Status, nullable(t.AuthorID), t.Title.EN, t.Title.UK, t.Description.EN, t.Description.UK).Scan(&id)
			if err != nil {
				return err
			}
		} else {
			tag, err := tx.Exec(ctx, `
				UPDATE topics SET track = $2, slug = $3, status = $4, title_en = $5, title_uk = $6,
				       description_en = $7, description_uk = $8, updated_at = now()
				WHERE id = $1 AND updated_at = $9`,
				id, t.Track, t.Slug, t.Status, t.Title.EN, t.Title.UK, t.Description.EN, t.Description.UK, expected)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return editor.ErrConflict
			}
		}
		if err := writeAudit(ctx, tx, a, au, id); err != nil {
			return err
		}
		var err error
		out, err = loadTopic(ctx, tx, id)
		return err
	})
	switch {
	case uniqueViolation(err, "topics_slug_key"):
		return editor.Topic{}, editor.ErrSlugTaken
	case errors.Is(err, editor.ErrConflict), errors.Is(err, editor.ErrNotFound):
		return editor.Topic{}, err
	case err != nil:
		return editor.Topic{}, fmt.Errorf("saving a topic: %w", err)
	}
	return out, nil
}

func (s *EditorStore) MoveTopic(ctx context.Context, id int64, delta int, owner int64, a editor.Actor, au editor.Audit) error {
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		var track string
		if err := tx.QueryRow(ctx, `SELECT track FROM topics WHERE id = $1 FOR UPDATE`, id).Scan(&track); errors.Is(err, pgx.ErrNoRows) {
			return editor.ErrNotFound
		} else if err != nil {
			return err
		}
		// Positions may repeat or have gaps, so the whole track is numbered again first.
		rows, err := tx.Query(ctx, `SELECT id, coalesce(author_id, 0) FROM topics WHERE track = $1 ORDER BY position, id FOR UPDATE`, track)
		if err != nil {
			return err
		}
		var ids, mine []int64
		for rows.Next() {
			var v, author int64
			if err := rows.Scan(&v, &author); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, v)
			if owner == 0 || author == owner {
				mine = append(mine, v)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		place := map[int64]int{}
		for i, v := range ids {
			place[v] = i + 1
		}
		at := -1
		for i, v := range mine {
			if v == id {
				at = i
			}
		}
		if at >= 0 && at+delta >= 0 && at+delta < len(mine) {
			other := mine[at+delta]
			place[id], place[other] = place[other], place[id] // they trade places; the others keep theirs
		}
		for v, pos := range place {
			if _, err := tx.Exec(ctx, `UPDATE topics SET position = $2 WHERE id = $1 AND position <> $2`, v, pos); err != nil {
				return err
			}
		}
		return writeAudit(ctx, tx, a, au, id)
	})
	if errors.Is(err, editor.ErrNotFound) {
		return err
	}
	if err != nil {
		return fmt.Errorf("moving a topic: %w", err)
	}
	return nil
}

func likePattern(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(s) + "%"
}

func (s *EditorStore) Tasks(ctx context.Context, f editor.TaskFilter, owner int64, limit, offset int) ([]editor.TaskRow, int, error) {
	args := []any{owner}
	where := []string{`($1::bigint = 0 OR t.author_id = $1)`}
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		p := arg(likePattern(q))
		where = append(where, `(t.title_en ILIKE `+p+` OR t.title_uk ILIKE `+p+` OR t.slug ILIKE `+p+`)`)
	}
	switch f.Status {
	case "draft", "published", "archived":
		where = append(where, `t.status = `+arg(f.Status))
	}
	switch f.Track {
	case "attack", "defence":
		where = append(where, `tp.track = `+arg(f.Track))
	}
	if f.Diff >= 1 && f.Diff <= 3 {
		where = append(where, `t.difficulty = `+arg(f.Diff))
	}
	if f.Author != "" {
		where = append(where, `lower(u.handle) = lower(`+arg(f.Author)+`)`)
	}
	lim, off := arg(limit), arg(offset)
	rows, err := s.pool.Query(ctx, `
		SELECT t.id, t.slug, t.title_en, t.title_uk, coalesce(tp.title_en, ''), coalesce(tp.title_uk, ''), coalesce(tp.track, ''),
		       t.difficulty,
		       coalesce((SELECT sum(q.points) FROM questions q WHERE q.task_id = t.id AND q.archived_at IS NULL), 0)::int,
		       t.status, coalesce(t.author_id, 0), coalesce(u.handle, ''), t.updated_at,
		       (SELECT count(DISTINCT s.user_id) FROM solves s JOIN questions q ON q.id = s.question_id WHERE q.task_id = t.id)::int,
		       count(*) OVER ()
		FROM tasks t
		LEFT JOIN topics tp ON tp.id = t.topic_id
		LEFT JOIN users u ON u.id = t.author_id
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY t.updated_at DESC, t.id DESC
		LIMIT `+lim+` OFFSET `+off, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing tasks: %w", err)
	}
	defer rows.Close()
	var out []editor.TaskRow
	total := 0
	for rows.Next() {
		var r editor.TaskRow
		if err := rows.Scan(&r.ID, &r.Slug, &r.Title.EN, &r.Title.UK, &r.TopicTitle.EN, &r.TopicTitle.UK, &r.Track,
			&r.Difficulty, &r.Points, &r.Status, &r.AuthorID, &r.AuthorHandle, &r.UpdatedAt, &r.Solvers, &total); err != nil {
			return nil, 0, fmt.Errorf("reading a task: %w", err)
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

func loadTask(ctx context.Context, q querier, id int64) (editor.Task, error) {
	var t editor.Task
	err := q.QueryRow(ctx, `
		SELECT t.id, coalesce(t.topic_id, 0), t.slug, t.difficulty, t.status, coalesce(t.author_id, 0), coalesce(u.handle, ''),
		       t.title_en, t.title_uk, t.summary_en, t.summary_uk, t.body_en, t.body_uk, t.steps_en, t.steps_uk, t.connection,
		       t.updated_at, t.created_at,
		       (SELECT count(DISTINCT s.user_id) FROM solves s JOIN questions q ON q.id = s.question_id WHERE q.task_id = t.id)::int
		FROM tasks t LEFT JOIN users u ON u.id = t.author_id WHERE t.id = $1`, id).Scan(
		&t.ID, &t.TopicID, &t.Slug, &t.Difficulty, &t.Status, &t.AuthorID, &t.AuthorHandle,
		&t.Title.EN, &t.Title.UK, &t.Summary.EN, &t.Summary.UK, &t.Body.EN, &t.Body.UK, &t.Steps.EN, &t.Steps.UK, &t.Connection,
		&t.UpdatedAt, &t.CreatedAt, &t.Solvers)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, editor.ErrNotFound
	}
	if err != nil {
		return t, err
	}
	qs, err := q.Query(ctx, `
		SELECT q.id, q.prompt_en, q.prompt_uk, q.points, q.format_hint, q.answer_mac IS NOT NULL, q.answer_sealed,
		       (SELECT count(*) FROM solves s WHERE s.question_id = q.id)::int
		FROM questions q WHERE q.task_id = $1 AND q.archived_at IS NULL ORDER BY q.position, q.id`, id)
	if err != nil {
		return t, err
	}
	for qs.Next() {
		var v editor.Question
		if err := qs.Scan(&v.ID, &v.Prompt.EN, &v.Prompt.UK, &v.Points, &v.Format, &v.HasAnswer, &v.Sealed, &v.Solves); err != nil {
			qs.Close()
			return t, err
		}
		t.Questions = append(t.Questions, v)
	}
	qs.Close()
	if err := qs.Err(); err != nil {
		return t, err
	}
	hs, err := q.Query(ctx, `SELECT id, text_en, text_uk FROM hints WHERE task_id = $1 ORDER BY position, id`, id)
	if err != nil {
		return t, err
	}
	for hs.Next() {
		var v editor.Hint
		if err := hs.Scan(&v.ID, &v.Text.EN, &v.Text.UK); err != nil {
			hs.Close()
			return t, err
		}
		t.Hints = append(t.Hints, v)
	}
	hs.Close()
	if err := hs.Err(); err != nil {
		return t, err
	}
	fs, err := q.Query(ctx, `SELECT id, name, size, storage_key, created_at FROM task_files WHERE task_id = $1 ORDER BY id`, id)
	if err != nil {
		return t, err
	}
	defer fs.Close()
	for fs.Next() {
		var v editor.File
		if err := fs.Scan(&v.ID, &v.Name, &v.Size, &v.Key, &v.CreatedAt); err != nil {
			return t, err
		}
		t.Files = append(t.Files, v)
	}
	return t, fs.Err()
}

func (s *EditorStore) Task(ctx context.Context, id int64) (editor.Task, error) {
	t, err := loadTask(ctx, s.pool, id)
	if err != nil && !errors.Is(err, editor.ErrNotFound) {
		return t, fmt.Errorf("finding a task: %w", err)
	}
	return t, err
}

func (s *EditorStore) SaveTask(ctx context.Context, t editor.Task, expected time.Time,
	secret editor.Secret, a editor.Actor, au editor.Audit) (editor.Task, error) {
	var out editor.Task
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		id := t.ID
		if id == 0 {
			err := tx.QueryRow(ctx, `
				INSERT INTO tasks (topic_id, slug, position, difficulty, status, author_id, title_en, title_uk, summary_en, summary_uk,
				                   body_en, body_uk, steps_en, steps_uk, connection)
				VALUES ($1, $2, (SELECT coalesce(max(position), 0) + 1 FROM tasks WHERE topic_id IS NOT DISTINCT FROM $1::bigint),
				        $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
				RETURNING id`,
				nullable(t.TopicID), t.Slug, t.Difficulty, t.Status, nullable(t.AuthorID), t.Title.EN, t.Title.UK, t.Summary.EN, t.Summary.UK,
				t.Body.EN, t.Body.UK, t.Steps.EN, t.Steps.UK, t.Connection).Scan(&id)
			if err != nil {
				return err
			}
		} else {
			tag, err := tx.Exec(ctx, `
				UPDATE tasks SET topic_id = $2, slug = $3, difficulty = $4, status = $5, title_en = $6, title_uk = $7,
				       summary_en = $8, summary_uk = $9, body_en = $10, body_uk = $11, steps_en = $12, steps_uk = $13,
				       connection = $14, updated_at = now()
				WHERE id = $1 AND updated_at = $15`,
				id, nullable(t.TopicID), t.Slug, t.Difficulty, t.Status, t.Title.EN, t.Title.UK, t.Summary.EN, t.Summary.UK,
				t.Body.EN, t.Body.UK, t.Steps.EN, t.Steps.UK, t.Connection, expected)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return editor.ErrConflict
			}
		}
		if err := saveQuestions(ctx, tx, id, t.Questions, secret); err != nil {
			return err
		}
		if err := saveHints(ctx, tx, id, t.Hints); err != nil {
			return err
		}
		if err := writeAudit(ctx, tx, a, au, id); err != nil {
			return err
		}
		var err error
		out, err = loadTask(ctx, tx, id)
		return err
	})
	switch {
	case uniqueViolation(err, "tasks_slug_key"):
		return editor.Task{}, editor.ErrSlugTaken
	case errors.Is(err, editor.ErrConflict), errors.Is(err, editor.ErrNotFound):
		return editor.Task{}, err
	case err != nil:
		return editor.Task{}, fmt.Errorf("saving a task: %w", err)
	}
	return out, nil
}

// saveQuestions writes the questions in the order of the form. A question that
// somebody has solved is archived instead of deleted: the points stay.
func saveQuestions(ctx context.Context, tx pgx.Tx, taskID int64, list []editor.Question, secret editor.Secret) error {
	pos := 0
	for _, q := range list {
		id := q.ID
		switch {
		case id == 0 && q.Remove:
			continue
		case id == 0:
			pos++
			if err := tx.QueryRow(ctx, `
				INSERT INTO questions (task_id, position, prompt_en, prompt_uk, points, format_hint)
				VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
				taskID, pos, q.Prompt.EN, q.Prompt.UK, q.Points, q.Format).Scan(&id); err != nil {
				return err
			}
		case q.Remove:
			var solved bool
			if err := tx.QueryRow(ctx, `
				SELECT EXISTS (SELECT 1 FROM solves WHERE question_id = $1) FROM questions
				WHERE id = $1 AND task_id = $2 AND archived_at IS NULL`, id, taskID).Scan(&solved); errors.Is(err, pgx.ErrNoRows) {
				return editor.ErrNotFound
			} else if err != nil {
				return err
			}
			var err error
			if solved {
				_, err = tx.Exec(ctx, `UPDATE questions SET archived_at = now() WHERE id = $1`, id)
			} else {
				_, err = tx.Exec(ctx, `DELETE FROM questions WHERE id = $1`, id)
			}
			if err != nil {
				return err
			}
			continue
		default:
			pos++
			tag, err := tx.Exec(ctx, `
				UPDATE questions SET position = $3, prompt_en = $4, prompt_uk = $5, points = $6, format_hint = $7
				WHERE id = $1 AND task_id = $2 AND archived_at IS NULL`,
				id, taskID, pos, q.Prompt.EN, q.Prompt.UK, q.Points, q.Format)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return editor.ErrNotFound // an id of another task: the form was altered
			}
		}
		if strings.TrimSpace(q.NewAnswer) != "" {
			mac, sealed, err := secret(id, q.NewAnswer)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE questions SET answer_mac = $2, answer_sealed = $3 WHERE id = $1`, id, mac, sealed); err != nil {
				return err
			}
		}
	}
	return nil
}

func saveHints(ctx context.Context, tx pgx.Tx, taskID int64, list []editor.Hint) error {
	pos := 0
	for _, h := range list {
		switch {
		case h.ID == 0 && h.Remove:
		case h.ID == 0:
			pos++
			if _, err := tx.Exec(ctx, `INSERT INTO hints (task_id, position, text_en, text_uk) VALUES ($1, $2, $3, $4)`,
				taskID, pos, h.Text.EN, h.Text.UK); err != nil {
				return err
			}
		case h.Remove:
			tag, err := tx.Exec(ctx, `DELETE FROM hints WHERE id = $1 AND task_id = $2`, h.ID, taskID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return editor.ErrNotFound
			}
		default:
			pos++
			tag, err := tx.Exec(ctx, `UPDATE hints SET position = $3, text_en = $4, text_uk = $5 WHERE id = $1 AND task_id = $2`,
				h.ID, taskID, pos, h.Text.EN, h.Text.UK)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return editor.ErrNotFound
			}
		}
	}
	return nil
}

func (s *EditorStore) SetTaskStatus(ctx context.Context, id int64, status string, expected time.Time, a editor.Actor, au editor.Audit) (editor.Task, error) {
	var out editor.Task
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE tasks SET status = $2, updated_at = now() WHERE id = $1 AND updated_at = $3`, id, status, expected)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return editor.ErrConflict
		}
		if err := writeAudit(ctx, tx, a, au, id); err != nil {
			return err
		}
		out, err = loadTask(ctx, tx, id)
		return err
	})
	if errors.Is(err, editor.ErrConflict) || errors.Is(err, editor.ErrNotFound) {
		return editor.Task{}, err
	}
	if err != nil {
		return editor.Task{}, fmt.Errorf("changing the status of a task: %w", err)
	}
	return out, nil
}

// DeleteTask removes a draft that nobody has solved and that has no files: the
// bytes of a file live outside the database and would be left behind.
func (s *EditorStore) DeleteTask(ctx context.Context, id int64, expected time.Time, a editor.Actor, au editor.Audit) error {
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		var busy bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM solves s JOIN questions q ON q.id = s.question_id WHERE q.task_id = $1)
			    OR EXISTS (SELECT 1 FROM task_files WHERE task_id = $1)`, id).Scan(&busy); err != nil {
			return err
		}
		if busy {
			return editor.ErrBusy
		}
		tag, err := tx.Exec(ctx, `DELETE FROM tasks WHERE id = $1 AND status = 'draft' AND updated_at = $2`, id, expected)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return editor.ErrConflict
		}
		return writeAudit(ctx, tx, a, au, id)
	})
	if errors.Is(err, editor.ErrBusy) || errors.Is(err, editor.ErrConflict) {
		return err
	}
	if err != nil {
		return fmt.Errorf("deleting a task: %w", err)
	}
	return nil
}

func (s *EditorStore) FreeSlug(ctx context.Context, table, slug string) (string, error) {
	switch table {
	case "topics", "tasks", "articles":
	default:
		return "", fmt.Errorf("unknown table %q", table)
	}
	for i := 0; i < 100; i++ {
		candidate := slug
		if i > 0 {
			candidate = slug + "-" + strconv.Itoa(i+1)
		}
		var taken bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM `+table+` WHERE slug = $1)`, candidate).Scan(&taken); err != nil {
			return "", fmt.Errorf("checking an address: %w", err)
		}
		if !taken {
			return candidate, nil
		}
	}
	return "", errors.New("no free address")
}
