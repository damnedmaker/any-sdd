-- +goose Up
-- The display name of who approved or answered (a login or an agent), next to
-- the subject; '' on rows written before, which read as unknown.
-- decided_name_at is the decided_at the name belongs to: a binary older than
-- this changes decided_at only, and the stale name then reads as unknown.
ALTER TABLE approvals ADD COLUMN by_name TEXT NOT NULL DEFAULT '';
ALTER TABLE decisions ADD COLUMN decided_name TEXT NOT NULL DEFAULT '';
ALTER TABLE decisions ADD COLUMN decided_name_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE approvals DROP COLUMN by_name;
ALTER TABLE decisions DROP COLUMN decided_name;
ALTER TABLE decisions DROP COLUMN decided_name_at;
