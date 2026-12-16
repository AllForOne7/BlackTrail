package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/AllForOne7/BlackTrail/internal/editor"
)

func (s *EditorStore) Articles(ctx context.Context, f editor.ArticleFilter, owner int64, limit, offset int) ([]editor.ArticleRow, int, error) {
	args := []any{owner}
	where := []string{`($1::bigint = 0 OR a.author_id = $1)`}
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		p := arg(likePattern(q))
		where = append(where, `(a.title_en ILIKE `+p+` OR a.title_uk ILIKE `+p+` OR a.slug ILIKE `+p+`)`)
	}
	switch f.Status {
	case "draft", "published":
		where = append(where, `a.status = `+arg(f.Status))
	}
	switch f.Track {
	case "attack", "defence":
		where = append(where, `tp.track = `+arg(f.Track))
	}
	if f.Author != "" {
		where = append(where, `lower(u.handle) = lower(`+arg(f.Author)+`)`)
	}
	lim, off := arg(limit), arg(offset)
	rows, err := s.pool.Query(ctx, `
		SELECT a.id, a.slug, a.title_en, a.title_uk, coalesce(tp.title_en, ''), coalesce(tp.title_uk, ''), coalesce(tp.track, ''),
		       a.status, coalesce(a.author_id, 0), coalesce(u.handle, ''), a.updated_at,
		       (SELECT count(*) FROM task_articles ta WHERE ta.article_id = a.id)::int,
		       count(*) OVER ()
		FROM articles a
		LEFT JOIN topics tp ON tp.id = a.topic_id
		LEFT JOIN users u ON u.id = a.author_id
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY a.updated_at DESC, a.id DESC
		LIMIT `+lim+` OFFSET `+off, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing articles: %w", err)
	}
	defer rows.Close()
	var out []editor.ArticleRow
	total := 0
	for rows.Next() {
		var r editor.ArticleRow
		if err := rows.Scan(&r.ID, &r.Slug, &r.Title.EN, &r.Title.UK, &r.TopicTitle.EN, &r.TopicTitle.UK, &r.Track,
			&r.Status, &r.AuthorID, &r.AuthorHandle, &r.UpdatedAt, &r.Tasks, &total); err != nil {
			return nil, 0, fmt.Errorf("reading an article: %w", err)
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

func loadArticle(ctx context.Context, q querier, id int64) (editor.Article, error) {
	var a editor.Article
	err := q.QueryRow(ctx, `
		SELECT a.id, coalesce(a.topic_id, 0), a.slug, a.status, coalesce(a.author_id, 0), coalesce(u.handle, ''),
		       a.title_en, a.title_uk, a.body_en, a.body_uk, a.quiz_en, a.quiz_uk, a.updated_at, a.created_at
		FROM articles a LEFT JOIN users u ON u.id = a.author_id WHERE a.id = $1`, id).Scan(
		&a.ID, &a.TopicID, &a.Slug, &a.Status, &a.AuthorID, &a.AuthorHandle,
		&a.Title.EN, &a.Title.UK, &a.Body.EN, &a.Body.UK,
		&a.Quiz.EN, &a.Quiz.UK, &a.UpdatedAt, &a.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, editor.ErrNotFound
	}
	if err != nil {
		return a, err
	}
	rows, err := q.Query(ctx, `
		SELECT t.id, t.title_en, t.title_uk, t.status, coalesce(t.author_id, 0)
		FROM task_articles ta JOIN tasks t ON t.id = ta.task_id
		WHERE ta.article_id = $1 ORDER BY ta.position, t.id`, id)
	if err != nil {
		return a, err
	}
	for rows.Next() {
		var t editor.TaskRef
		if err := rows.Scan(&t.ID, &t.Title.EN, &t.Title.UK, &t.Status, &t.AuthorID); err != nil {
			rows.Close()
			return a, err
		}
		a.Tasks = append(a.Tasks, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return a, err
	}
	ims, err := q.Query(ctx, `SELECT id, content_type, size, storage_key, created_at FROM article_images WHERE article_id = $1 ORDER BY id`, id)
	if err != nil {
		return a, err
	}
	defer ims.Close()
	for ims.Next() {
		var im editor.Image
		if err := ims.Scan(&im.ID, &im.ContentType, &im.Size, &im.Key, &im.CreatedAt); err != nil {
			return a, err
		}
		a.Images = append(a.Images, im)
	}
	return a, ims.Err()
}

func (s *EditorStore) Article(ctx context.Context, id int64) (editor.Article, error) {
	a, err := loadArticle(ctx, s.pool, id)
	if err != nil && !errors.Is(err, editor.ErrNotFound) {
		return a, fmt.Errorf("finding an article: %w", err)
	}
	return a, err
}

func (s *EditorStore) TaskOptions(ctx context.Context, owner int64) ([]editor.TaskRef, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, title_en, title_uk, status, coalesce(author_id, 0) FROM tasks
		WHERE ($1::bigint = 0 OR author_id = $1) AND status <> 'archived'
		ORDER BY lower(coalesce(nullif(title_uk, ''), title_en)), id LIMIT 500`, owner)
	if err != nil {
		return nil, fmt.Errorf("listing tasks to link: %w", err)
	}
	defer rows.Close()
	var out []editor.TaskRef
	for rows.Next() {
		var t editor.TaskRef
		if err := rows.Scan(&t.ID, &t.Title.EN, &t.Title.UK, &t.Status, &t.AuthorID); err != nil {
			return nil, fmt.Errorf("reading a task to link: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *EditorStore) SaveArticle(ctx context.Context, art editor.Article, expected time.Time, a editor.Actor, au editor.Audit) (editor.Article, error) {
	var out editor.Article
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		id := art.ID
		if id == 0 {
			err := tx.QueryRow(ctx, `
				INSERT INTO articles (topic_id, slug, position, status, author_id, title_en, title_uk, body_en, body_uk, quiz_en, quiz_uk)
				VALUES ($1, $2, (SELECT coalesce(max(position), 0) + 1 FROM articles WHERE topic_id IS NOT DISTINCT FROM $1::bigint),
				        $3, $4, $5, $6, $7, $8, $9, $10)
				RETURNING id`,
				nullable(art.TopicID), art.Slug, art.Status, nullable(art.AuthorID), art.Title.EN, art.Title.UK, art.Body.EN, art.Body.UK,
				art.Quiz.EN, art.Quiz.UK).Scan(&id)
			if err != nil {
				return err
			}
		} else {
			tag, err := tx.Exec(ctx, `
				UPDATE articles SET topic_id = $2, slug = $3, status = $4, title_en = $5, title_uk = $6,
				       body_en = $7, body_uk = $8, quiz_en = $10, quiz_uk = $11, updated_at = now()
				WHERE id = $1 AND updated_at = $9`,
				id, nullable(art.TopicID), art.Slug, art.Status, art.Title.EN, art.Title.UK, art.Body.EN, art.Body.UK, expected,
				art.Quiz.EN, art.Quiz.UK)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return editor.ErrConflict
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM task_articles WHERE article_id = $1`, id); err != nil {
			return err
		}
		for i, t := range art.Tasks {
			if _, err := tx.Exec(ctx, `INSERT INTO task_articles (task_id, article_id, position) VALUES ($1, $2, $3)`, t.ID, id, i+1); err != nil {
				return err
			}
		}
		if err := writeAudit(ctx, tx, a, au, id); err != nil {
			return err
		}
		var err error
		out, err = loadArticle(ctx, tx, id)
		return err
	})
	var pg *pgconn.PgError
	switch {
	case uniqueViolation(err, "articles_slug_key"):
		return editor.Article{}, editor.ErrSlugTaken
	case errors.As(err, &pg) && pg.Code == "23503":
		// A task or a topic was removed while the form was open.
		return editor.Article{}, editor.ErrConflict
	case errors.Is(err, editor.ErrConflict), errors.Is(err, editor.ErrNotFound):
		return editor.Article{}, err
	case err != nil:
		return editor.Article{}, fmt.Errorf("saving an article: %w", err)
	}
	return out, nil
}

func (s *EditorStore) SetArticleStatus(ctx context.Context, id int64, status string, expected time.Time, a editor.Actor, au editor.Audit) (editor.Article, error) {
	var out editor.Article
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE articles SET status = $2, updated_at = now() WHERE id = $1 AND updated_at = $3`, id, status, expected)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return editor.ErrConflict
		}
		if err := writeAudit(ctx, tx, a, au, id); err != nil {
			return err
		}
		out, err = loadArticle(ctx, tx, id)
		return err
	})
	if errors.Is(err, editor.ErrConflict) || errors.Is(err, editor.ErrNotFound) {
		return editor.Article{}, err
	}
	if err != nil {
		return editor.Article{}, fmt.Errorf("changing the status of an article: %w", err)
	}
	return out, nil
}

// DeleteArticle removes a draft that has no images: the bytes of an image live
// outside the database and would be left behind.
func (s *EditorStore) DeleteArticle(ctx context.Context, id int64, expected time.Time, a editor.Actor, au editor.Audit) error {
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		var busy bool
		// Pictures belong to the article; results of its test are the history of people.
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM article_images WHERE article_id = $1)
			OR EXISTS (SELECT 1 FROM quiz_attempts WHERE article_id = $1)`, id).Scan(&busy); err != nil {
			return err
		}
		if busy {
			return editor.ErrBusy
		}
		tag, err := tx.Exec(ctx, `DELETE FROM articles WHERE id = $1 AND status = 'draft' AND updated_at = $2`, id, expected)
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
		return fmt.Errorf("deleting an article: %w", err)
	}
	return nil
}
