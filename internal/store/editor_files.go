package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/AllForOne7/BlackTrail/internal/editor"
)

// lockRow locks the record that owns attachments, so that two uploads cannot
// both pass the limit. It returns ErrNotFound for a record that is gone.
func lockRow(ctx context.Context, tx pgx.Tx, table string, id int64) error {
	var got int64
	err := tx.QueryRow(ctx, `SELECT id FROM `+table+` WHERE id = $1 FOR UPDATE`, id).Scan(&got)
	if errors.Is(err, pgx.ErrNoRows) {
		return editor.ErrNotFound
	}
	return err
}

func (s *EditorStore) AddTaskFile(ctx context.Context, taskID int64, f editor.File, a editor.Actor, au editor.Audit) (editor.File, error) {
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		if err := lockRow(ctx, tx, "tasks", taskID); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM task_files WHERE task_id = $1`, taskID).Scan(&n); err != nil {
			return err
		}
		if n >= editor.MaxFiles {
			return editor.ErrLimit
		}
		if err := tx.QueryRow(ctx, `INSERT INTO task_files (task_id, name, size, storage_key, uploaded_by) VALUES ($1, $2, $3, $4, $5) RETURNING id, created_at`,
			taskID, f.Name, f.Size, f.Key, nullable(a.ID)).Scan(&f.ID, &f.CreatedAt); err != nil {
			return err
		}
		return writeAudit(ctx, tx, a, au, taskID)
	})
	if errors.Is(err, editor.ErrLimit) || errors.Is(err, editor.ErrNotFound) {
		return editor.File{}, err
	}
	if err != nil {
		return editor.File{}, fmt.Errorf("adding a file: %w", err)
	}
	return f, nil
}

func (s *EditorStore) DeleteTaskFile(ctx context.Context, taskID, fileID int64, a editor.Actor, au editor.Audit) (string, error) {
	var key string
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `DELETE FROM task_files WHERE id = $1 AND task_id = $2 RETURNING storage_key`, fileID, taskID).Scan(&key)
		if errors.Is(err, pgx.ErrNoRows) {
			return editor.ErrNotFound
		}
		if err != nil {
			return err
		}
		return writeAudit(ctx, tx, a, au, taskID)
	})
	if errors.Is(err, editor.ErrNotFound) {
		return "", err
	}
	if err != nil {
		return "", fmt.Errorf("deleting a file: %w", err)
	}
	return key, nil
}

func (s *EditorStore) AddArticleImage(ctx context.Context, articleID int64, im editor.Image, a editor.Actor, au editor.Audit) (editor.Image, error) {
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		if err := lockRow(ctx, tx, "articles", articleID); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM article_images WHERE article_id = $1`, articleID).Scan(&n); err != nil {
			return err
		}
		if n >= editor.MaxImages {
			return editor.ErrLimit
		}
		if err := tx.QueryRow(ctx, `INSERT INTO article_images (article_id, name, content_type, size, storage_key, uploaded_by) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id, created_at`,
			articleID, im.Name, im.ContentType, im.Size, im.Key, nullable(a.ID)).Scan(&im.ID, &im.CreatedAt); err != nil {
			return err
		}
		return writeAudit(ctx, tx, a, au, articleID)
	})
	if errors.Is(err, editor.ErrLimit) || errors.Is(err, editor.ErrNotFound) {
		return editor.Image{}, err
	}
	if err != nil {
		return editor.Image{}, fmt.Errorf("adding an image: %w", err)
	}
	return im, nil
}

func (s *EditorStore) DeleteArticleImage(ctx context.Context, articleID, imageID int64, a editor.Actor, au editor.Audit) (string, error) {
	var key string
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `DELETE FROM article_images WHERE id = $1 AND article_id = $2 RETURNING storage_key`, imageID, articleID).Scan(&key)
		if errors.Is(err, pgx.ErrNoRows) {
			return editor.ErrNotFound
		}
		if err != nil {
			return err
		}
		return writeAudit(ctx, tx, a, au, articleID)
	})
	if errors.Is(err, editor.ErrNotFound) {
		return "", err
	}
	if err != nil {
		return "", fmt.Errorf("deleting an image: %w", err)
	}
	return key, nil
}

func (s *EditorStore) ArticleImage(ctx context.Context, articleID, imageID int64) (editor.Image, error) {
	var im editor.Image
	err := s.pool.QueryRow(ctx, `SELECT id, content_type, size, storage_key, created_at FROM article_images WHERE id = $1 AND article_id = $2`,
		imageID, articleID).Scan(&im.ID, &im.ContentType, &im.Size, &im.Key, &im.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return im, editor.ErrNotFound
	}
	if err != nil {
		return im, fmt.Errorf("finding an image: %w", err)
	}
	return im, nil
}
