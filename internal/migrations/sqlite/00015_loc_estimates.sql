-- +goose Up
-- Optional estimates of lines changed: option_loc is a JSON array parallel to
-- options (null for no estimate), base_loc the lines already there.
ALTER TABLE decisions ADD COLUMN option_loc TEXT NOT NULL DEFAULT '[]';
ALTER TABLE specs ADD COLUMN base_loc INTEGER;
