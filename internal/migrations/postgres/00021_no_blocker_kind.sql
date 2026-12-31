-- +goose Up
-- The blocker kind is gone: what only a person can do is a to-do.
UPDATE tasks SET kind = 'task' WHERE kind = 'blocker';
ALTER TABLE tasks DROP CONSTRAINT tasks_kind_check;
ALTER TABLE tasks ADD CONSTRAINT tasks_kind_check CHECK (kind = 'task');

-- +goose Down
-- Which tasks were blockers is not restored.
ALTER TABLE tasks DROP CONSTRAINT tasks_kind_check;
ALTER TABLE tasks ADD CONSTRAINT tasks_kind_check CHECK (kind IN ('task', 'blocker'));
