-- +goose Up

-- A second, reversible copy of an answer, so that an administrator can read it
-- again. It is encrypted with a key derived from the answer key, which is not in
-- the database. Answers saved before this migration have no such copy.
ALTER TABLE questions ADD COLUMN answer_sealed bytea
    CHECK (octet_length(answer_sealed) BETWEEN 28 AND 2048); -- AES-256-GCM: nonce, text, tag

-- +goose Down
ALTER TABLE questions DROP COLUMN answer_sealed;
