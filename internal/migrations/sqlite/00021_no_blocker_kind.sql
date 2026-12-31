-- +goose Up
-- The blocker kind is gone: what only a person can do is a to-do. Adding the
-- column again makes every task a plain one; SQLite cannot change a check.
ALTER TABLE tasks DROP COLUMN kind;
ALTER TABLE tasks ADD COLUMN kind TEXT NOT NULL DEFAULT 'task' CHECK (kind = 'task');

-- +goose Down
-- Which tasks were blockers is not restored.
ALTER TABLE tasks DROP COLUMN kind;
ALTER TABLE tasks ADD COLUMN kind TEXT NOT NULL DEFAULT 'task' CHECK (kind IN ('task', 'blocker'));
