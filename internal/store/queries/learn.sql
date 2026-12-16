-- Queries of tasks, answers and hints. Time comes from the application.

-- name: PublishedTask :one
-- A task is visible only while it and its topic are published.
SELECT t.id, t.slug, t.position, t.difficulty, t.title_en, t.title_uk, t.body_en, t.body_uk,
       t.steps_en, t.steps_uk, t.connection, t.topic_id,
       tp.slug AS topic_slug, tp.track, tp.title_en AS topic_title_en, tp.title_uk AS topic_title_uk
FROM tasks t
JOIN topics tp ON tp.id = t.topic_id
WHERE t.slug = @slug AND t.status = 'published' AND tp.status = 'published';

-- name: ActiveQuestions :many
SELECT id, prompt_en, prompt_uk, points, format_hint
FROM questions
WHERE task_id = @task_id AND archived_at IS NULL
ORDER BY position, id;

-- name: TaskHints :many
SELECT id, text_en, text_uk
FROM hints
WHERE task_id = @task_id
ORDER BY position, id;

-- name: UserSolves :many
-- Includes questions archived since: their points still belong to the person.
SELECT s.question_id, s.points, s.solved_at
FROM solves s
JOIN questions q ON q.id = s.question_id
WHERE s.user_id = @user_id AND q.task_id = @task_id;

-- name: UserRevealedHints :many
SELECT r.hint_id
FROM hint_reveals r
JOIN hints h ON h.id = r.hint_id
WHERE r.user_id = @user_id AND h.task_id = @task_id;

-- name: PreviousTask :one
SELECT slug, title_en, title_uk
FROM tasks
WHERE topic_id = @topic_id AND status = 'published'
  AND (position < @position OR (position = @position AND id < @id))
ORDER BY position DESC, id DESC
LIMIT 1;

-- name: NextTask :one
SELECT slug, title_en, title_uk
FROM tasks
WHERE topic_id = @topic_id AND status = 'published'
  AND (position > @position OR (position = @position AND id > @id))
ORDER BY position, id
LIMIT 1;

-- name: QuestionForCheck :one
SELECT q.id, q.task_id, q.answer_mac, t.slug AS task_slug
FROM questions q
JOIN tasks t ON t.id = q.task_id
JOIN topics tp ON tp.id = t.topic_id
WHERE q.id = @id AND q.archived_at IS NULL AND t.status = 'published' AND tp.status = 'published';

-- name: InsertSolve :one
-- Takes the points the question has at this moment. No row comes back when the
-- person had solved it already (or the question was archived in the meantime).
INSERT INTO solves (user_id, question_id, points, solved_at)
SELECT @user_id, q.id, q.points, @now
FROM questions q
WHERE q.id = @question_id AND q.archived_at IS NULL
ON CONFLICT DO NOTHING
RETURNING points;

-- name: InsertAttempt :exec
INSERT INTO attempts (user_id, question_id, created_at)
VALUES (@user_id, @question_id, @now);

-- name: InsertHintReveal :exec
INSERT INTO hint_reveals (user_id, hint_id, revealed_at)
VALUES (@user_id, @hint_id, @now)
ON CONFLICT DO NOTHING;

-- name: CatalogTasks :many
-- Every published task of a published topic with the counts of the visitor.
-- user_id 0 matches nobody, so a guest gets zeros. "solved" counts only the
-- questions that are still active; "earned" keeps points of archived ones.
SELECT t.slug, t.position, t.difficulty, t.title_en, t.title_uk, t.summary_en, t.summary_uk,
       tp.slug AS topic_slug, tp.track, tp.title_en AS topic_title_en, tp.title_uk AS topic_title_uk,
       COALESCE(q.n, 0)::int AS questions,
       COALESCE(q.points, 0)::int AS points,
       COALESCE(s.solved, 0)::int AS solved,
       COALESCE(s.earned, 0)::int AS earned
FROM tasks t
JOIN topics tp ON tp.id = t.topic_id
LEFT JOIN LATERAL (
    SELECT count(*) AS n, sum(points) AS points
    FROM questions WHERE task_id = t.id AND archived_at IS NULL
) q ON true
LEFT JOIN LATERAL (
    SELECT count(*) FILTER (WHERE qq.archived_at IS NULL) AS solved, sum(sv.points) AS earned
    FROM solves sv JOIN questions qq ON qq.id = sv.question_id
    WHERE sv.user_id = @user_id AND qq.task_id = t.id
) s ON true
WHERE t.status = 'published' AND tp.status = 'published'
ORDER BY tp.track, tp.position, tp.id, t.position, t.id;

-- name: TaskFileList :many
SELECT id, name, size FROM task_files WHERE task_id = @task_id ORDER BY id;

-- name: FileForDownload :one
-- A file is served only while its task and topic are published.
SELECT f.id, f.name, f.size, f.storage_key
FROM task_files f
JOIN tasks t ON t.id = f.task_id
JOIN topics tp ON tp.id = t.topic_id
WHERE t.slug = @slug AND f.id = @id AND t.status = 'published' AND tp.status = 'published';

-- name: ArticleImageForView :one
-- A picture is served only while its article is published.
SELECT i.id, i.content_type, i.size, i.storage_key
FROM article_images i
JOIN articles a ON a.id = i.article_id
WHERE a.slug = @slug AND i.id = @id AND a.status = 'published';

-- name: TaskArticles :many
SELECT a.slug, a.title_en, a.title_uk, a.body_en, a.body_uk
FROM task_articles ta
JOIN articles a ON a.id = ta.article_id
WHERE ta.task_id = @task_id AND a.status = 'published'
ORDER BY ta.position, a.id;

-- name: PublishedArticle :one
-- The topic is shown only when it is published too.
SELECT a.id, a.slug, a.title_en, a.title_uk, a.body_en, a.body_uk, a.quiz_en, a.quiz_uk,
       COALESCE(tp.slug, '')::text AS topic_slug, COALESCE(tp.track, '')::text AS track,
       COALESCE(tp.title_en, '')::text AS topic_title_en, COALESCE(tp.title_uk, '')::text AS topic_title_uk
FROM articles a
LEFT JOIN topics tp ON tp.id = a.topic_id AND tp.status = 'published'
WHERE a.slug = @slug AND a.status = 'published';

-- name: ArticleTaskSlugs :many
SELECT t.slug
FROM task_articles ta
JOIN tasks t ON t.id = ta.task_id
JOIN topics tp ON tp.id = t.topic_id
WHERE ta.article_id = @article_id AND t.status = 'published' AND tp.status = 'published'
ORDER BY t.position, t.id;

-- name: PublishedTopics :many
SELECT slug, track, title_en, title_uk, description_en, description_uk
FROM topics WHERE status = 'published'
ORDER BY track, position, id;

-- name: TopicArticles :many
-- Published articles of published topics, in the order of their topic; the
-- number of words gives the reading time without sending the texts.
SELECT a.slug, tp.slug AS topic_slug, a.title_en, a.title_uk,
       a.words_en, a.words_uk
FROM articles a
JOIN topics tp ON tp.id = a.topic_id
WHERE a.status = 'published' AND tp.status = 'published'
ORDER BY tp.track, tp.position, tp.id, a.position, a.id;

-- name: MarkArticleOpened :exec
INSERT INTO article_reads (user_id, article_id, first_at, last_at)
VALUES (@user_id, @article_id, @at, @at)
ON CONFLICT (user_id, article_id) DO UPDATE SET last_at = excluded.last_at;

-- name: QuizRecord :one
-- The best hand-in of one person and how many there were.
SELECT correct, total, count(*) OVER ()::int AS attempts
FROM quiz_attempts
WHERE user_id = @user_id AND article_id = @article_id
ORDER BY correct * 1000 / total DESC, id
LIMIT 1;

-- name: AddQuizAttempt :exec
INSERT INTO quiz_attempts (user_id, article_id, correct, total, wrong, created_at)
VALUES (@user_id, @article_id, @correct, @total, @wrong, @created_at);

-- name: ArticleList :many
-- Every published article with what the visitor has done with it (nothing for
-- user_id 0). best_percent is -1 while the test has not been handed in.
SELECT a.slug, a.title_en, a.title_uk, a.words_en, a.words_uk,
       (a.quiz_en <> '' OR a.quiz_uk <> '')::boolean AS has_quiz,
       COALESCE(tp.slug, '')::text AS topic_slug, COALESCE(tp.track, '')::text AS track,
       COALESCE(tp.title_en, '')::text AS topic_title_en, COALESCE(tp.title_uk, '')::text AS topic_title_uk,
       EXISTS (SELECT 1 FROM article_reads r WHERE r.article_id = a.id AND r.user_id = @user_id) AS opened,
       COALESCE((SELECT max(q.correct * 100 / q.total) FROM quiz_attempts q
                 WHERE q.article_id = a.id AND q.user_id = @user_id), -1)::int AS best_percent
FROM articles a
LEFT JOIN topics tp ON tp.id = a.topic_id AND tp.status = 'published'
WHERE a.status = 'published'
ORDER BY tp.track, tp.position, tp.id, a.position, a.id;
