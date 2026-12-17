-- +goose Up

-- A class or a course group. The teacher's report is read for one group at a
-- time. A person is in one group at most; deleting a group only takes the
-- people out of it.
CREATE TABLE study_groups (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name       text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 60 AND name = btrim(name)),
    created_at timestamptz NOT NULL DEFAULT now()
);
-- Two groups may not differ only in letter case: people would choose the wrong one.
CREATE UNIQUE INDEX study_groups_name_idx ON study_groups (lower(name));

ALTER TABLE users ADD COLUMN group_id bigint REFERENCES study_groups ON DELETE SET NULL;
CREATE INDEX users_group_idx ON users (group_id) WHERE group_id IS NOT NULL;

-- +goose Down
DROP INDEX users_group_idx;
ALTER TABLE users DROP COLUMN group_id;
DROP TABLE study_groups;
