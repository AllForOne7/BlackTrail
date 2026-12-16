-- +goose Up

-- The reading time of an article is shown on the pages of tracks, topics and
-- tasks. Counting the words of every text on every request is what made those
-- pages slow, so the database keeps the counts with the texts.
ALTER TABLE articles
    ADD COLUMN words_en int NOT NULL GENERATED ALWAYS AS
        (COALESCE(array_length(regexp_split_to_array(NULLIF(btrim(body_en), ''), '\s+'), 1), 0)) STORED,
    ADD COLUMN words_uk int NOT NULL GENERATED ALWAYS AS
        (COALESCE(array_length(regexp_split_to_array(NULLIF(btrim(body_uk), ''), '\s+'), 1), 0)) STORED;

-- +goose Down
ALTER TABLE articles DROP COLUMN words_en, DROP COLUMN words_uk;
