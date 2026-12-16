-- +goose Up

-- The test of an article is text in the language of the article (see
-- learn.ParseQuiz), so it is written and translated the same way as the body.
ALTER TABLE articles
    ADD COLUMN quiz_en text NOT NULL DEFAULT '' CHECK (char_length(quiz_en) <= 20000),
    ADD COLUMN quiz_uk text NOT NULL DEFAULT '' CHECK (char_length(quiz_uk) <= 20000);

-- Who opened which article, for the report of the administrator.
CREATE TABLE article_reads (
    user_id    bigint      NOT NULL REFERENCES users ON DELETE CASCADE,
    article_id bigint      NOT NULL REFERENCES articles ON DELETE CASCADE,
    first_at   timestamptz NOT NULL DEFAULT now(),
    last_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, article_id)
);
CREATE INDEX article_reads_article ON article_reads (article_id);

-- One row for every time a test was handed in. The score is stored, because the
-- test may be changed later. An article with results is not deleted.
CREATE TABLE quiz_attempts (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id    bigint      NOT NULL REFERENCES users ON DELETE CASCADE,
    article_id bigint      NOT NULL REFERENCES articles ON DELETE RESTRICT,
    correct    smallint    NOT NULL CHECK (correct >= 0),
    total      smallint    NOT NULL CHECK (total BETWEEN 1 AND 30),
    wrong      smallint[]  NOT NULL DEFAULT '{}', -- numbers of the questions answered wrongly
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (correct <= total)
);
CREATE INDEX quiz_attempts_user ON quiz_attempts (user_id, article_id, id);
CREATE INDEX quiz_attempts_article ON quiz_attempts (article_id);

-- +goose Down
DROP TABLE quiz_attempts, article_reads;
ALTER TABLE articles DROP COLUMN quiz_en, DROP COLUMN quiz_uk;
