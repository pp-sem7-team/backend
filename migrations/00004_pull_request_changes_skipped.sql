-- +goose Up

ALTER TABLE pull_requests
    ADD COLUMN changes_skipped BOOLEAN NOT NULL DEFAULT false;

-- +goose Down

ALTER TABLE pull_requests
    DROP COLUMN changes_skipped;
