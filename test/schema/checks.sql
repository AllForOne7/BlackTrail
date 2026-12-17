-- Checks of the schema rules. Runs on an empty migrated database and leaves test rows behind.
\set ON_ERROR_STOP on

-- expect_error runs a statement that must be refused.
CREATE FUNCTION expect_error(label text, stmt text) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    BEGIN
        EXECUTE stmt;
    EXCEPTION WHEN integrity_constraint_violation THEN
        RETURN;
    END;
    RAISE EXCEPTION 'CHECK FAILED, statement was accepted: %', label;
END
$$;

CREATE FUNCTION expect(label text, ok boolean) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    IF ok IS NOT TRUE THEN
        RAISE EXCEPTION 'CHECK FAILED: %', label;
    END IF;
END
$$;

INSERT INTO users (handle, password_hash, role) VALUES
    ('root', '$argon2id$x', 'admin'), ('writer', '$argon2id$x', 'author'),
    ('olena', '$argon2id$x', 'student'), ('mriya', '$argon2id$x', 'student'), ('quitter', '$argon2id$x', 'student');

SELECT expect_error('short handle', $q$INSERT INTO users (handle, password_hash) VALUES ('ab', '$argon2id$x')$q$);
SELECT expect_error('cyrillic handle', $q$INSERT INTO users (handle, password_hash) VALUES ('олена', '$argon2id$x')$q$);
SELECT expect_error('handle differs only in case', $q$INSERT INTO users (handle, password_hash) VALUES ('OLENA', '$argon2id$x')$q$);
SELECT expect_error('plain password', $q$INSERT INTO users (handle, password_hash) VALUES ('plain', 'secret123')$q$);

SELECT expect_error('demote last admin', $q$UPDATE users SET role = 'student' WHERE handle = 'root'$q$);
SELECT expect_error('disable last admin', $q$UPDATE users SET active = false WHERE handle = 'root'$q$);
SELECT expect_error('delete last admin', $q$DELETE FROM users WHERE handle = 'root'$q$);
UPDATE users SET about = 'still editable' WHERE handle = 'root';
UPDATE users SET role = 'admin' WHERE handle = 'writer';
SELECT expect_error('demote all admins at once', $q$UPDATE users SET role = 'student' WHERE role = 'admin'$q$);
UPDATE users SET role = 'author' WHERE handle = 'writer';

INSERT INTO topics (track, slug, title_uk, status) VALUES ('attack', 'hidden-paths', 'Приховані шляхи', 'published');
SELECT expect_error('publish untitled topic', $q$INSERT INTO topics (track, slug, status) VALUES ('attack', 'x', 'published')$q$);
SELECT expect_error('bad slug', $q$INSERT INTO topics (track, slug) VALUES ('attack', 'Bad Slug')$q$);

INSERT INTO tasks (topic_id, slug, title_uk, body_uk, status, author_id)
SELECT t.id, v.slug, v.slug, 'body', v.status, u.id
FROM topics t, users u, (VALUES ('backup', 'published'), ('draft-one', 'draft')) AS v(slug, status)
WHERE u.handle = 'writer';
SELECT expect_error('publish without topic', $q$INSERT INTO tasks (slug, title_uk, body_uk, status) VALUES ('a', 't', 'b', 'published')$q$);
SELECT expect_error('publish without body', $q$UPDATE tasks SET body_uk = '' WHERE slug = 'backup'$q$);
SELECT expect_error('summary with line break', $q$UPDATE tasks SET summary_uk = E'a\nb' WHERE slug = 'backup'$q$);

INSERT INTO questions (task_id, position, points, answer_mac)
SELECT id, v.position, v.points, decode(repeat('ab', 32), 'hex')
FROM tasks, (VALUES (1, 40), (2, 60)) AS v(position, points) WHERE slug = 'backup';
INSERT INTO questions (task_id, points) SELECT id, 10 FROM tasks WHERE slug = 'draft-one';
SELECT expect_error('zero points', $q$UPDATE questions SET points = 0$q$);
SELECT expect_error('short mac', $q$UPDATE questions SET answer_mac = '\x00'$q$);
SELECT expect_error('short sealed answer', $q$UPDATE questions SET answer_sealed = '\x00'$q$);

INSERT INTO hints (task_id, text_uk) SELECT id, 'hint' FROM tasks;
INSERT INTO task_files (task_id, name, size, storage_key) SELECT id, 'headers.txt', 2048, md5(slug) FROM tasks;
SELECT expect_error('file name with path', $q$UPDATE task_files SET name = '../etc/passwd'$q$);
SELECT expect_error('file name with newline', $q$UPDATE task_files SET name = E'a\nb'$q$);
SELECT expect_error('file over 40 MiB', $q$UPDATE task_files SET size = 41943041$q$);
UPDATE task_files SET size = 41943040;
UPDATE task_files SET size = 2048;
UPDATE task_files SET name = 'резервна копія (1).tar.gz';

-- olena solves both questions, mriya reaches the same total later, root and writer are not ranked.
INSERT INTO solves (user_id, question_id, points, solved_at)
SELECT u.id, q.id, q.points, timestamptz '2026-01-01' + v.after
FROM (VALUES ('olena', interval '1 hour'), ('mriya', interval '2 hours'), ('writer', interval '0'), ('quitter', interval '3 hours')) AS v(handle, after)
JOIN users u ON u.handle = v.handle
JOIN questions q ON q.points IN (40, 60);
INSERT INTO attempts (user_id, question_id) SELECT u.id, q.id FROM users u, questions q WHERE u.handle = 'quitter';
INSERT INTO hint_reveals (user_id, hint_id) SELECT u.id, h.id FROM users u, hints h WHERE u.handle = 'quitter';
INSERT INTO sessions (token_hash, user_id, expires_at) SELECT decode(repeat('cd', 32), 'hex'), id, now() FROM users WHERE handle = 'quitter';
INSERT INTO audit_log (actor_id, actor_handle, action) SELECT id, handle, 'test' FROM users WHERE handle = 'quitter';

SELECT expect_error('second solve of one question',
    $q$INSERT INTO solves (user_id, question_id, points) SELECT user_id, question_id, 1 FROM solves LIMIT 1$q$);
SELECT expect_error('delete a solved task', $q$DELETE FROM tasks WHERE slug = 'backup'$q$);
SELECT expect_error('delete a solved question', $q$DELETE FROM questions WHERE points = 40$q$);
SELECT expect_error('delete a topic with tasks', $q$DELETE FROM topics$q$);

-- Reading and tests (migration 00005).
INSERT INTO articles (slug, title_en) VALUES ('read-art', 'Read');
INSERT INTO article_reads (user_id, article_id) SELECT u.id, a.id FROM users u, articles a WHERE u.handle = 'quitter' AND a.slug = 'read-art';
INSERT INTO quiz_attempts (user_id, article_id, correct, total) SELECT u.id, a.id, 4, 6 FROM users u, articles a WHERE u.handle = 'quitter' AND a.slug = 'read-art';
SELECT expect_error('second read row of one article',
    $q$INSERT INTO article_reads (user_id, article_id) SELECT user_id, article_id FROM article_reads$q$);
SELECT expect_error('more right answers than questions', $q$UPDATE quiz_attempts SET correct = 7$q$);
SELECT expect_error('delete an article with results', $q$DELETE FROM articles WHERE slug = 'read-art'$q$);

DELETE FROM users WHERE handle = 'quitter';
SELECT expect('deleting a user removes the personal rows', NOT EXISTS (
    SELECT 1 FROM users u RIGHT JOIN (
        SELECT user_id FROM solves UNION ALL SELECT user_id FROM attempts
        UNION ALL SELECT user_id FROM hint_reveals UNION ALL SELECT user_id FROM sessions
        UNION ALL SELECT user_id FROM article_reads UNION ALL SELECT user_id FROM quiz_attempts) x ON x.user_id = u.id
    WHERE u.id IS NULL) AND NOT EXISTS (SELECT 1 FROM sessions) AND NOT EXISTS (SELECT 1 FROM attempts));
SELECT expect('the journal keeps the name', (SELECT actor_id IS NULL AND actor_handle = 'quitter' FROM audit_log));

SELECT expect('leaderboard: students only, earlier wins a tie',
    (SELECT string_agg(handle, ',' ORDER BY total DESC, reached, id) FROM (
        SELECT u.id, u.handle, sum(s.points) AS total, max(s.solved_at) AS reached
        FROM users u JOIN solves s ON s.user_id = u.id
        WHERE u.role = 'student' AND u.active GROUP BY u.id) board) = 'olena,mriya');

-- A new question makes a finished task unfinished; archiving it restores the state.
CREATE VIEW finished AS
SELECT u.handle, t.slug FROM users u CROSS JOIN tasks t
WHERE t.status = 'published' AND NOT EXISTS (
    SELECT 1 FROM questions q WHERE q.task_id = t.id AND q.archived_at IS NULL
    AND NOT EXISTS (SELECT 1 FROM solves s WHERE s.question_id = q.id AND s.user_id = u.id));
SELECT expect('task is finished', EXISTS (SELECT 1 FROM finished WHERE handle = 'olena' AND slug = 'backup'));
INSERT INTO questions (task_id, position, points) SELECT id, 3, 5 FROM tasks WHERE slug = 'backup';
SELECT expect('new question reopens it', NOT EXISTS (SELECT 1 FROM finished WHERE handle = 'olena'));
UPDATE questions SET archived_at = now() WHERE points = 5;
SELECT expect('archived question is not required', EXISTS (SELECT 1 FROM finished WHERE handle = 'olena'));

DELETE FROM tasks WHERE slug = 'draft-one';
SELECT expect('an unsolved draft goes away with its parts',
    (SELECT count(*) FROM hints) = 1 AND (SELECT count(*) FROM task_files) = 1);

DELETE FROM users WHERE handle = 'writer';
SELECT expect('content outlives its author', (SELECT count(*) FROM tasks WHERE author_id IS NULL) = 1);

-- Admin tools (migration 00002): who uploaded a file, the name of a picture, erasing an account.
INSERT INTO users (handle, password_hash, role) VALUES ('leaver', '$argon2id$x', 'author'), ('stayer', '$argon2id$x', 'student');
INSERT INTO articles (slug, author_id, title_en) SELECT 'erase-art', id, 'Erase' FROM users WHERE handle = 'leaver';
INSERT INTO article_images (article_id, name, content_type, size, storage_key, uploaded_by)
    SELECT a.id, 'схема.png', 'image/png', 10, repeat('e', 32), u.id FROM articles a, users u WHERE a.slug = 'erase-art' AND u.handle = 'leaver';
SELECT expect('a picture keeps its name and uploader',
    (SELECT name = 'схема.png' AND uploaded_by IS NOT NULL FROM article_images WHERE storage_key = repeat('e', 32)));
INSERT INTO article_images (article_id, content_type, size, storage_key)
    SELECT id, 'image/png', 1, repeat('d', 32) FROM articles WHERE slug = 'erase-art';
SELECT expect('a picture without a name gets an empty one', (SELECT name = '' AND uploaded_by IS NULL FROM article_images WHERE storage_key = repeat('d', 32)));
DO $$ BEGIN
    BEGIN
        INSERT INTO article_images (article_id, name, content_type, size, storage_key)
            SELECT id, 'a/b.png', 'image/png', 1, repeat('f', 32) FROM articles WHERE slug = 'erase-art';
        RAISE EXCEPTION 'a name with a slash was accepted';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
END $$;
INSERT INTO audit_log (actor_id, actor_handle, action, target_type) SELECT id, 'leaver', 'task.create', 'task' FROM users WHERE handle = 'leaver';
INSERT INTO audit_log (actor_id, actor_handle, action, target_type) SELECT id, 'stayer', 'task.create', 'task' FROM users WHERE handle = 'stayer';
INSERT INTO sessions (token_hash, user_id, expires_at) SELECT decode(repeat('ab', 32), 'hex'), id, now() + interval '1 day' FROM users WHERE handle = 'leaver';
SELECT expect('erase_user removes the account', erase_user((SELECT id FROM users WHERE handle = 'leaver')));
SELECT expect('the account is gone with its sessions', NOT EXISTS (SELECT 1 FROM users WHERE handle = 'leaver') AND NOT EXISTS (SELECT 1 FROM sessions WHERE token_hash = decode(repeat('ab', 32), 'hex')));
SELECT expect('the journal keeps the entries without the nick',
    (SELECT count(*) FROM audit_log WHERE actor_id IS NULL AND actor_handle LIKE 'deleted-%') = 1
    AND NOT EXISTS (SELECT 1 FROM audit_log WHERE actor_handle = 'leaver'));
SELECT expect('other entries are not touched', EXISTS (SELECT 1 FROM audit_log WHERE actor_handle = 'stayer'));
SELECT expect('content and files stay without an author and an uploader',
    (SELECT author_id IS NULL FROM articles WHERE slug = 'erase-art') AND (SELECT uploaded_by IS NULL FROM article_images WHERE storage_key = repeat('e', 32)));
SELECT expect('erasing nobody says so', NOT erase_user(-1));

-- Groups: the name is trimmed, not empty, not too long, and unique whatever the case.
SELECT expect_error('empty group name', $q$INSERT INTO study_groups (name) VALUES ('')$q$);
SELECT expect_error('group name with spaces at the ends', $q$INSERT INTO study_groups (name) VALUES (' KN-21 ')$q$);
SELECT expect_error('group name too long', $q$INSERT INTO study_groups (name) VALUES (repeat('x', 61))$q$);
INSERT INTO study_groups (name) VALUES ('KN-21');
SELECT expect_error('group differs only in case', $q$INSERT INTO study_groups (name) VALUES ('kn-21')$q$);
UPDATE users SET group_id = (SELECT id FROM study_groups WHERE name = 'KN-21') WHERE handle IN ('olena', 'mriya');
SELECT expect_error('a person in a group that does not exist', $q$UPDATE users SET group_id = -1 WHERE handle = 'olena'$q$);
DELETE FROM study_groups WHERE name = 'KN-21';
SELECT expect('deleting a group takes people out of it and keeps them', (SELECT count(*) FROM users WHERE handle IN ('olena', 'mriya') AND group_id IS NULL) = 2);

\echo schema checks passed
