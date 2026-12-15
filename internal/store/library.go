package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/AllForOne7/BlackTrail/internal/editor"
	"github.com/AllForOne7/BlackTrail/internal/library"
	"github.com/AllForOne7/BlackTrail/internal/sweep"
)

// LibraryStore reads the files and pictures of every task and article and
// removes the unused ones.
type LibraryStore struct{ *Store }

// NewLibraryStore returns the library on the same connections.
func NewLibraryStore(s *Store) *LibraryStore { return &LibraryStore{s} }

var _ library.Store = (*LibraryStore)(nil)

// items is one list of both kinds. The columns are the same on both sides.
const itemsSQL = `
SELECT * FROM (
  SELECT 'file' AS kind, f.id, f.name, '' AS content_type, f.size, f.created_at AS at,
         coalesce(f.uploaded_by, 0) AS uploader_id, coalesce(u.handle, '') AS uploader,
         t.id AS parent_id, t.slug AS parent_slug, t.title_uk AS parent_uk, t.title_en AS parent_en, t.status AS parent_status,
         false AS referenced
  FROM task_files f JOIN tasks t ON t.id = f.task_id LEFT JOIN users u ON u.id = f.uploaded_by
  UNION ALL
  SELECT 'image', i.id, i.name, i.content_type, i.size, i.created_at,
         coalesce(i.uploaded_by, 0), coalesce(u.handle, ''),
         a.id, a.slug, a.title_uk, a.title_en, a.status,
         (a.body_uk ~ ('img:' || i.id || '([^0-9]|$)') OR a.body_en ~ ('img:' || i.id || '([^0-9]|$)'))
  FROM article_images i JOIN articles a ON a.id = i.article_id LEFT JOIN users u ON u.id = i.uploaded_by
) x`

var imageTypes = map[string]string{"png": "image/png", "jpeg": "image/jpeg", "gif": "image/gif", "webp": "image/webp"}

func (s *LibraryStore) List(ctx context.Context, f library.Filter, limit, offset int) ([]library.Item, int, library.Totals, error) {
	var where []string
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	if f.Query != "" {
		where = append(where, `x.name ILIKE `+arg(likePattern(f.Query)))
	}
	switch f.Type {
	case library.File:
		where = append(where, `x.kind = 'file'`)
	case library.Image:
		where = append(where, `x.kind = 'image'`)
	default:
		if ct, ok := imageTypes[f.Type]; ok {
			where = append(where, `x.content_type = `+arg(ct))
		}
	}
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}
	var totals library.Totals
	var out []library.Item
	var total int
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM (`+itemsSQL+`) x`+cond, args...).Scan(&total); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			SELECT (SELECT count(*) FROM task_files), coalesce((SELECT sum(size) FROM task_files), 0)::bigint,
			       (SELECT count(*) FROM article_images), coalesce((SELECT sum(size) FROM article_images), 0)::bigint`).
			Scan(&totals.Files, &totals.FileBytes, &totals.Images, &totals.ImageBytes); err != nil {
			return err
		}
		order := `x.at DESC, x.kind, x.id DESC`
		switch f.Sort {
		case library.SortSize:
			order = `x.size DESC, x.at DESC, x.id DESC`
		case library.SortName:
			order = `lower(x.name), x.id`
		}
		q := `SELECT x.kind, x.id, x.name, x.content_type, x.size, x.at, x.uploader_id, x.uploader,
		             x.parent_id, x.parent_slug, x.parent_uk, x.parent_en, x.parent_status, x.referenced
		      FROM (` + itemsSQL + `) x` + cond + ` ORDER BY ` + order + ` LIMIT ` + arg(limit) + ` OFFSET ` + arg(offset)
		rows, err := tx.Query(ctx, q, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var it library.Item
			if err := rows.Scan(&it.Kind, &it.ID, &it.Name, &it.ContentType, &it.Size, &it.At, &it.UploaderID, &it.Uploader,
				&it.ParentID, &it.ParentSlug, &it.ParentTitle.UK, &it.ParentTitle.EN, &it.ParentStatus, &it.Referenced); err != nil {
				return err
			}
			out = append(out, it)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, 0, library.Totals{}, fmt.Errorf("reading the library: %w", err)
	}
	return out, total, totals, nil
}

func (s *LibraryStore) Remove(ctx context.Context, kind string, id int64, actor library.Actor) (library.Removed, error) {
	var res library.Removed
	err := s.withTx(ctx, func(tx pgx.Tx) error {
		var q string
		switch kind {
		case library.File:
			q = `SELECT f.task_id, f.name, f.size, f.storage_key, t.status, t.slug, false
			     FROM task_files f JOIN tasks t ON t.id = f.task_id WHERE f.id = $1`
		default:
			q = `SELECT i.article_id, i.name, i.size, i.storage_key, a.status, a.slug,
			            (a.body_uk ~ ('img:' || i.id || '([^0-9]|$)') OR a.body_en ~ ('img:' || i.id || '([^0-9]|$)'))
			     FROM article_images i JOIN articles a ON a.id = i.article_id WHERE i.id = $1`
		}
		// First read which parent it is, then lock the parent, then read again:
		// a task cannot be published between the check and the deletion.
		var parent int64
		if err := tx.QueryRow(ctx, q, id).Scan(&parent, new(string), new(int64), new(string), new(string), new(string), new(bool)); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return library.ErrNotFound
			}
			return err
		}
		table := "tasks"
		if kind == library.Image {
			table = "articles"
		}
		if err := lockRow(ctx, tx, table, parent); err != nil {
			if errors.Is(err, editor.ErrNotFound) {
				return library.ErrNotFound
			}
			return err
		}
		var (
			name, key, status, slug string
			size                    int64
			referenced              bool
		)
		if err := tx.QueryRow(ctx, q, id).Scan(&parent, &name, &size, &key, &status, &slug, &referenced); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return library.ErrNotFound // removed by somebody else meanwhile
			}
			return err
		}
		switch {
		case kind == library.File && status == editor.Published:
			return &library.InUseError{Reason: library.ReasonPublished}
		case kind == library.File && status == editor.Archived:
			return &library.InUseError{Reason: library.ReasonArchived}
		case kind == library.Image && referenced:
			return &library.InUseError{Reason: library.ReasonReferenced}
		}
		del := `DELETE FROM task_files WHERE id = $1`
		action, target := "task.file.delete", "task"
		if kind == library.Image {
			del, action, target = `DELETE FROM article_images WHERE id = $1`, "article.image.delete", "article"
		}
		if _, err := tx.Exec(ctx, del, id); err != nil {
			return err
		}
		res = library.Removed{Key: key, Item: library.Item{Kind: kind, ID: id, Name: name, Size: size, ParentID: parent, ParentSlug: slug}}
		return writeAudit(ctx, tx, editor.Actor{ID: actor.ID, Handle: actor.Handle, Role: actor.Role},
			editor.Audit{Action: action, TargetType: target, Details: map[string]any{"slug": slug, "name": name, "via": "library"}}, parent)
	})
	var inUse *library.InUseError
	if errors.Is(err, library.ErrNotFound) || errors.As(err, &inUse) {
		return library.Removed{}, err
	}
	if err != nil {
		return library.Removed{}, fmt.Errorf("removing from the library: %w", err)
	}
	return res, nil
}

func (s *LibraryStore) Find(ctx context.Context, kind string, id int64) (library.Item, error) {
	q := `SELECT f.name, '', f.size, f.storage_key FROM task_files f WHERE f.id = $1`
	if kind == library.Image {
		q = `SELECT i.name, i.content_type, i.size, i.storage_key FROM article_images i WHERE i.id = $1`
	}
	it := library.Item{Kind: kind, ID: id}
	err := s.pool.QueryRow(ctx, q, id).Scan(&it.Name, &it.ContentType, &it.Size, &it.Key)
	if errors.Is(err, pgx.ErrNoRows) {
		return it, library.ErrNotFound
	}
	if err != nil {
		return it, fmt.Errorf("finding an item: %w", err)
	}
	return it, nil
}

// SweepStore answers the questions of the storage sweep.
type SweepStore struct{ *Store }

// NewSweepStore returns the sweep's view of the database.
func NewSweepStore(s *Store) *SweepStore { return &SweepStore{s} }

var _ sweep.Store = (*SweepStore)(nil)

// sweepLock is the number of the advisory lock that one sweep holds.
const sweepLock = 7_262_001

func (s *SweepStore) Referenced(ctx context.Context, keys []string) (map[string]bool, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT storage_key FROM task_files WHERE storage_key = ANY($1)
		UNION SELECT storage_key FROM article_images WHERE storage_key = ANY($1)`, keys)
	if err != nil {
		return nil, fmt.Errorf("looking for records of files: %w", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out[k] = true
	}
	return out, rows.Err()
}

func (s *SweepStore) Refs(ctx context.Context, after sweep.Ref, limit int) ([]sweep.Ref, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT kind, id, storage_key FROM (
		  SELECT 'file' AS kind, id, storage_key FROM task_files
		  UNION ALL SELECT 'image', id, storage_key FROM article_images) x
		WHERE (kind, id) > ($1::text, $2::bigint) ORDER BY kind, id LIMIT $3`, after.Kind, after.ID, limit)
	if err != nil {
		return nil, fmt.Errorf("listing records of files: %w", err)
	}
	defer rows.Close()
	var out []sweep.Ref
	for rows.Next() {
		var r sweep.Ref
		if err := rows.Scan(&r.Kind, &r.ID, &r.Key); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// TryLock takes a lock that lives on one connection, which is kept until unlock.
func (s *SweepStore) TryLock(ctx context.Context) (func(), bool, error) {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return nil, false, err
	}
	var ok bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, sweepLock).Scan(&ok); err != nil {
		conn.Release()
		return nil, false, err
	}
	if !ok {
		conn.Release()
		return nil, false, nil
	}
	return func() {
		// A fresh context: the sweep may have been cancelled, the lock must still go.
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := conn.Exec(c, `SELECT pg_advisory_unlock($1)`, sweepLock); err != nil {
			conn.Conn().Close(c) // closing the connection frees the lock
		}
		conn.Release()
	}, true, nil
}

func (s *SweepStore) Audit(ctx context.Context, a sweep.Actor, action string, details map[string]any) error {
	handle := a.Handle
	if a.CLI {
		handle = "cli"
	}
	return writeAudit(ctx, s.pool, editor.Actor{ID: a.ID, Handle: handle, Role: a.Role}, editor.Audit{Action: action, TargetType: "storage", Details: details}, 0)
}
