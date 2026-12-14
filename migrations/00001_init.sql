-- Schema of the first version. Rules come from docs/spec.md, notes are in docs/schema.md.
-- +goose Up

CREATE TABLE users (
    id                   bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    handle               text        NOT NULL CHECK (handle ~ '^[A-Za-z0-9_.-]{3,32}$'),
    password_hash        text        NOT NULL CHECK (password_hash LIKE '$argon2id$%'),
    role                 text        NOT NULL DEFAULT 'student' CHECK (role IN ('student', 'author', 'admin')),
    active               boolean     NOT NULL DEFAULT true,
    must_change_password boolean     NOT NULL DEFAULT false,
    about                text        NOT NULL DEFAULT '' CHECK (char_length(about) <= 300),
    lang                 text        CHECK (lang IN ('en', 'uk')),       -- NULL: cookie, then browser
    theme                text        CHECK (theme IN ('light', 'dark')), -- NULL: follow the system
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX users_handle_key ON users (lower(handle));

-- +goose StatementBegin
CREATE FUNCTION keep_last_admin() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.role = 'admin' AND OLD.active
       AND (TG_OP = 'DELETE' OR NEW.role <> 'admin' OR NOT NEW.active) THEN
        -- Serialises concurrent changes: without it two admins could demote each other.
        -- Relies on READ COMMITTED, where the next statement sees what the other side committed.
        PERFORM pg_advisory_xact_lock(hashtext('users.last_admin'));
        IF NOT EXISTS (SELECT 1 FROM users WHERE role = 'admin' AND active AND id <> OLD.id) THEN
            RAISE EXCEPTION 'the last active admin cannot be removed'
                USING ERRCODE = 'check_violation', CONSTRAINT = 'users_last_admin';
        END IF;
    END IF;
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd

CREATE TRIGGER users_keep_last_admin
    BEFORE UPDATE OF role, active OR DELETE ON users
    FOR EACH ROW EXECUTE FUNCTION keep_last_admin();

CREATE TABLE sessions (
    token_hash   bytea       PRIMARY KEY CHECK (octet_length(token_hash) = 32), -- SHA-256 of the cookie value
    user_id      bigint      NOT NULL REFERENCES users ON DELETE CASCADE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL
);
CREATE INDEX sessions_user_idx ON sessions (user_id);
CREATE INDEX sessions_expires_idx ON sessions (expires_at);

CREATE TABLE topics (
    id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    track          text        NOT NULL CHECK (track IN ('attack', 'defence')),
    slug           text        NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$' AND char_length(slug) <= 80),
    position       integer     NOT NULL DEFAULT 0,
    status         text        NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'published')),
    author_id      bigint      REFERENCES users ON DELETE SET NULL,
    title_en       text        NOT NULL DEFAULT '' CHECK (char_length(title_en) <= 200),
    title_uk       text        NOT NULL DEFAULT '' CHECK (char_length(title_uk) <= 200),
    description_en text        NOT NULL DEFAULT '',
    description_uk text        NOT NULL DEFAULT '',
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT topics_publishable CHECK (status <> 'published' OR title_en <> '' OR title_uk <> '')
);
CREATE INDEX topics_order_idx ON topics (track, position, id);

CREATE TABLE tasks (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    topic_id   bigint      REFERENCES topics ON DELETE RESTRICT, -- NULL only while a draft
    slug       text        NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$' AND char_length(slug) <= 80),
    position   integer     NOT NULL DEFAULT 0,
    difficulty smallint    NOT NULL DEFAULT 1 CHECK (difficulty BETWEEN 1 AND 3),
    status     text        NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'published', 'archived')),
    author_id  bigint      REFERENCES users ON DELETE SET NULL,
    title_en   text        NOT NULL DEFAULT '' CHECK (char_length(title_en) <= 200),
    title_uk   text        NOT NULL DEFAULT '' CHECK (char_length(title_uk) <= 200),
    summary_en text        NOT NULL DEFAULT '' CHECK (char_length(summary_en) <= 200 AND summary_en !~ '[\n\r]'),
    summary_uk text        NOT NULL DEFAULT '' CHECK (char_length(summary_uk) <= 200 AND summary_uk !~ '[\n\r]'),
    body_en    text        NOT NULL DEFAULT '',
    body_uk    text        NOT NULL DEFAULT '',
    steps_en   text        NOT NULL DEFAULT '',
    steps_uk   text        NOT NULL DEFAULT '',
    connection text        NOT NULL DEFAULT '', -- never sent to guests
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT tasks_publishable CHECK (
        status <> 'published'
        OR (topic_id IS NOT NULL AND (title_en <> '' OR title_uk <> '') AND (body_en <> '' OR body_uk <> '')))
);
CREATE INDEX tasks_order_idx ON tasks (topic_id, position, id);

CREATE TABLE questions (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    task_id     bigint      NOT NULL REFERENCES tasks ON DELETE CASCADE,
    position    integer     NOT NULL DEFAULT 0,
    prompt_en   text        NOT NULL DEFAULT '',
    prompt_uk   text        NOT NULL DEFAULT '',
    answer_mac  bytea       CHECK (octet_length(answer_mac) = 32), -- HMAC-SHA256, key outside the database
    points      integer     NOT NULL CHECK (points > 0),
    format_hint text        NOT NULL DEFAULT '' CHECK (char_length(format_hint) <= 100),
    archived_at timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX questions_task_idx ON questions (task_id, position, id);

CREATE TABLE hints (
    id       bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    task_id  bigint  NOT NULL REFERENCES tasks ON DELETE CASCADE,
    position integer NOT NULL DEFAULT 0,
    text_en  text    NOT NULL DEFAULT '',
    text_uk  text    NOT NULL DEFAULT ''
);
CREATE INDEX hints_task_idx ON hints (task_id, position, id);

CREATE TABLE hint_reveals (
    user_id     bigint      NOT NULL REFERENCES users ON DELETE CASCADE,
    hint_id     bigint      NOT NULL REFERENCES hints ON DELETE CASCADE,
    revealed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, hint_id)
);
CREATE INDEX hint_reveals_hint_idx ON hint_reveals (hint_id);

CREATE TABLE articles (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    topic_id   bigint      REFERENCES topics ON DELETE SET NULL,
    slug       text        NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$' AND char_length(slug) <= 80),
    position   integer     NOT NULL DEFAULT 0,
    status     text        NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'published')),
    author_id  bigint      REFERENCES users ON DELETE SET NULL,
    title_en   text        NOT NULL DEFAULT '' CHECK (char_length(title_en) <= 200),
    title_uk   text        NOT NULL DEFAULT '' CHECK (char_length(title_uk) <= 200),
    body_en    text        NOT NULL DEFAULT '',
    body_uk    text        NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT articles_publishable CHECK (
        status <> 'published' OR ((title_en <> '' OR title_uk <> '') AND (body_en <> '' OR body_uk <> '')))
);
CREATE INDEX articles_order_idx ON articles (topic_id, position, id);

CREATE TABLE task_articles (
    task_id    bigint  NOT NULL REFERENCES tasks ON DELETE CASCADE,
    article_id bigint  NOT NULL REFERENCES articles ON DELETE CASCADE,
    position   integer NOT NULL DEFAULT 0,
    PRIMARY KEY (task_id, article_id)
);
CREATE INDEX task_articles_article_idx ON task_articles (article_id);

CREATE TABLE task_files (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    task_id     bigint      NOT NULL REFERENCES tasks ON DELETE CASCADE,
    name        text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 200 AND name !~ '[/\\[:cntrl:]]'),
    size        bigint      NOT NULL CHECK (size BETWEEN 0 AND 26214400), -- 25 MiB
    storage_key text        NOT NULL UNIQUE CHECK (storage_key ~ '^[a-z0-9]{16,64}$'),
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX task_files_task_idx ON task_files (task_id);

CREATE TABLE article_images (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    article_id   bigint      NOT NULL REFERENCES articles ON DELETE CASCADE, -- decides who may see it
    content_type text        NOT NULL CHECK (content_type IN ('image/png', 'image/jpeg', 'image/gif', 'image/webp')),
    size         bigint      NOT NULL CHECK (size BETWEEN 1 AND 26214400),
    storage_key  text        NOT NULL UNIQUE CHECK (storage_key ~ '^[a-z0-9]{16,64}$'),
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX article_images_article_idx ON article_images (article_id);

-- The only source of points and progress: there are no counters elsewhere.
CREATE TABLE solves (
    user_id     bigint      NOT NULL REFERENCES users ON DELETE CASCADE,
    question_id bigint      NOT NULL REFERENCES questions ON DELETE RESTRICT, -- solved content is archived
    points      integer     NOT NULL CHECK (points > 0), -- value at the moment of solving
    solved_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, question_id)
);
CREATE INDEX solves_question_idx ON solves (question_id);
CREATE INDEX solves_recent_idx ON solves (user_id, solved_at DESC);

-- The fact of a wrong answer: who, where, when. Submitted text is never stored. Rows live for 90 days.
CREATE TABLE attempts (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id     bigint      NOT NULL REFERENCES users ON DELETE CASCADE,
    question_id bigint      NOT NULL REFERENCES questions ON DELETE CASCADE,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX attempts_question_idx ON attempts (question_id, created_at);
CREATE INDEX attempts_user_idx ON attempts (user_id);
CREATE INDEX attempts_age_idx ON attempts (created_at);

CREATE TABLE audit_log (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    actor_id     bigint      REFERENCES users ON DELETE SET NULL,
    actor_handle text        NOT NULL, -- survives deletion of the account
    action       text        NOT NULL,
    target_type  text        NOT NULL DEFAULT '',
    target_id    bigint,
    details      jsonb       NOT NULL DEFAULT '{}',
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_log_time_idx ON audit_log (created_at DESC, id DESC);
CREATE INDEX audit_log_actor_idx ON audit_log (actor_id);

-- +goose Down
DROP TABLE audit_log, attempts, solves, article_images, task_files, task_articles, articles,
    hint_reveals, hints, questions, tasks, topics, sessions, users;
DROP FUNCTION keep_last_admin();
