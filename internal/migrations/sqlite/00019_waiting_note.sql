-- +goose Up
-- What a spec waits for besides its blockers: a note, its optional date and
-- the date that has not woken the developer yet.
ALTER TABLE specs ADD COLUMN wait_note TEXT NOT NULL DEFAULT '';
ALTER TABLE specs ADD COLUMN wait_date TEXT NOT NULL DEFAULT '';
ALTER TABLE specs ADD COLUMN wait_armed TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE specs DROP COLUMN wait_armed;
ALTER TABLE specs DROP COLUMN wait_date;
ALTER TABLE specs DROP COLUMN wait_note;
