package editor

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Limits of attachments; the database holds the same numbers.
const (
	MaxFileBytes  = 40 << 20 // a task file, such as a container image
	MaxImageBytes = 25 << 20 // a picture of an article
	MaxFiles      = 20
	MaxImages     = 30
	maxNameRunes  = 200
	fallbackName  = "file"
)

var (
	// ErrLimit means the task or article already has as many files as it may have.
	ErrLimit = errors.New("too many files")
	// ErrArchived means the record is archived and cannot be changed.
	ErrArchived = errors.New("archived")
)

// File is a file of a task, as the editor sees it. Key says where the bytes
// are; it never reaches a page.
type File struct {
	ID        int64
	Name      string
	Size      int64
	Key       string
	CreatedAt time.Time
}

// Image is a picture of an article.
type Image struct {
	ID          int64
	Name        string // as it was uploaded, cleaned; empty for pictures from before names were kept
	ContentType string
	Size        int64
	Key         string
	CreatedAt   time.Time
}

// CleanFileName makes a name that is safe to store and to show: no path, no
// control or invisible formatting characters (which can make "gpj.exe" look
// like "exe.jpg"), at most 200 characters, never empty.
func CleanFileName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	var b strings.Builder
	for _, r := range name {
		switch {
		case r == utf8.RuneError, unicode.IsControl(r), unicode.Is(unicode.Cf, r), r == '\u2028', r == '\u2029':
			continue
		}
		b.WriteRune(r)
	}
	out := strings.TrimSpace(b.String())
	if utf8.RuneCountInString(out) > maxNameRunes {
		out = string([]rune(out)[:maxNameRunes])
	}
	out = strings.Trim(out, " .")
	if out == "" {
		return fallbackName
	}
	return out
}

// AddTaskFile records a file that was stored under key. The task must be one
// the actor may change and must not be archived.
func (s *Service) AddTaskFile(ctx context.Context, a Actor, taskID int64, name string, size int64, key string) (File, error) {
	t, err := s.Task(ctx, a, taskID)
	if err != nil {
		return File{}, err
	}
	if t.Status == Archived {
		return File{}, ErrArchived
	}
	if size < 0 || size > MaxFileBytes {
		return File{}, ErrLimit
	}
	name = CleanFileName(name)
	return s.store.AddTaskFile(ctx, t.ID, File{Name: name, Size: size, Key: key}, a, Audit{Action: "task.file.add", TargetType: "task",
		Details: map[string]any{"slug": t.Slug, "name": name, "size": size}})
}

// DeleteTaskFile removes a file of a task and returns the key of its bytes, so
// that the caller can delete them.
func (s *Service) DeleteTaskFile(ctx context.Context, a Actor, taskID, fileID int64) (string, error) {
	t, err := s.Task(ctx, a, taskID)
	if err != nil {
		return "", err
	}
	if t.Status == Archived {
		return "", ErrArchived
	}
	name := ""
	for _, f := range t.Files {
		if f.ID == fileID {
			name = f.Name
		}
	}
	return s.store.DeleteTaskFile(ctx, t.ID, fileID, a, Audit{Action: "task.file.delete", TargetType: "task",
		Details: map[string]any{"slug": t.Slug, "name": name}})
}

// AddArticleImage records a picture that was stored under key.
func (s *Service) AddArticleImage(ctx context.Context, a Actor, articleID int64, name, contentType string, size int64, key string) (Image, error) {
	art, err := s.Article(ctx, a, articleID)
	if err != nil {
		return Image{}, err
	}
	if size < 1 || size > MaxImageBytes {
		return Image{}, ErrLimit
	}
	return s.store.AddArticleImage(ctx, art.ID, Image{Name: CleanFileName(name), ContentType: contentType, Size: size, Key: key}, a, Audit{Action: "article.image.add", TargetType: "article",
		Details: map[string]any{"slug": art.Slug, "type": contentType, "size": size}})
}

// DeleteArticleImage removes a picture and returns the key of its bytes.
func (s *Service) DeleteArticleImage(ctx context.Context, a Actor, articleID, imageID int64) (string, error) {
	art, err := s.Article(ctx, a, articleID)
	if err != nil {
		return "", err
	}
	return s.store.DeleteArticleImage(ctx, art.ID, imageID, a, Audit{Action: "article.image.delete", TargetType: "article",
		Details: map[string]any{"slug": art.Slug, "image": imageID}})
}

// ArticleImage finds a picture of an article the actor may change, for showing
// it in the editor.
func (s *Service) ArticleImage(ctx context.Context, a Actor, articleID, imageID int64) (Image, error) {
	art, err := s.Article(ctx, a, articleID)
	if err != nil {
		return Image{}, err
	}
	return s.store.ArticleImage(ctx, art.ID, imageID)
}
