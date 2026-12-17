-- +goose Up

-- A task file may be up to 40 MiB (a container image does not fit in 25).
-- Pictures of articles keep their limit of 25 MiB.
ALTER TABLE task_files DROP CONSTRAINT task_files_size_check;
ALTER TABLE task_files ADD CONSTRAINT task_files_size_check CHECK (size BETWEEN 0 AND 41943040);

-- +goose Down
-- Fails while a file larger than 25 MiB is attached to a task: remove it first.
ALTER TABLE task_files DROP CONSTRAINT task_files_size_check;
ALTER TABLE task_files ADD CONSTRAINT task_files_size_check CHECK (size BETWEEN 0 AND 26214400);
