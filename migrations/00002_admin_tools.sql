-- +goose Up

-- Who uploaded a file or a picture, for the library of files. Old rows have no
-- uploader. The name of a picture is the name it had when it was uploaded.
ALTER TABLE task_files ADD COLUMN uploaded_by bigint REFERENCES users ON DELETE SET NULL;
ALTER TABLE article_images ADD COLUMN uploaded_by bigint REFERENCES users ON DELETE SET NULL;
ALTER TABLE article_images ADD COLUMN name text NOT NULL DEFAULT ''
    CHECK (char_length(name) <= 200 AND name !~ '[/\\[:cntrl:]]');
-- Deleting an account looks these rows up by the column.
CREATE INDEX task_files_uploader_idx ON task_files (uploaded_by) WHERE uploaded_by IS NOT NULL;
CREATE INDEX article_images_uploader_idx ON article_images (uploaded_by) WHERE uploaded_by IS NOT NULL;
CREATE INDEX audit_log_action_idx ON audit_log (action, created_at DESC);
CREATE INDEX audit_log_target_idx ON audit_log (target_type, target_id, created_at DESC);

-- The statistics of wrong answers filter by person inside a period. The index
-- also serves everything the plain index on user_id served (the cascade of an
-- account deletion), and with both in place the planner chose the plain one for
-- period queries, which was slower: 270 ms against 150 ms on 600 000 rows.
CREATE INDEX attempts_user_time_idx ON attempts (user_id, created_at);
DROP INDEX attempts_user_idx;

-- Erasing an account. The journal cannot be changed by the application, so the
-- one change that it needs, replacing the nick of the person with a number, is
-- done here, inside the same statement that removes the account, and it can
-- change nothing else. The sessions, solves, attempts and hint openings go with
-- the account; content stays without an author; uploaded files stay.
-- +goose StatementBegin
CREATE FUNCTION erase_user(uid bigint) RETURNS boolean
    LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
    UPDATE audit_log SET actor_handle = 'deleted-' || uid WHERE actor_id = uid;
    DELETE FROM users WHERE id = uid;
    RETURN FOUND;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION erase_user(bigint) FROM PUBLIC;

-- +goose Down
DROP FUNCTION erase_user(bigint);
CREATE INDEX attempts_user_idx ON attempts (user_id);
DROP INDEX attempts_user_time_idx, audit_log_target_idx, audit_log_action_idx,
    article_images_uploader_idx, task_files_uploader_idx;
ALTER TABLE article_images DROP COLUMN name, DROP COLUMN uploaded_by;
ALTER TABLE task_files DROP COLUMN uploaded_by;
