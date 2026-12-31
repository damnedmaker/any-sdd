-- +goose Up
-- To-dos are numbered T-n from the counter of the tasks, so a number is one or
-- the other. Existing to-dos get new numbers, and the events naming them follow.
-- The default also serves an older release that runs on this schema.
-- An old pod keeps serving: an insert not yet committed would be missed.
LOCK TABLE todos IN ACCESS EXCLUSIVE MODE;
CREATE TEMPORARY TABLE todo_numbers ON COMMIT DROP AS
    SELECT id AS old, nextval('tasks_id_seq') AS new FROM (SELECT id FROM todos ORDER BY id) t;
ALTER TABLE todos ALTER COLUMN id DROP IDENTITY;
ALTER TABLE todos ALTER COLUMN id SET DEFAULT nextval('tasks_id_seq');
-- through negative ids, as old and new numbers overlap
UPDATE todos SET id = -id;
UPDATE todos SET id = n.new FROM todo_numbers n WHERE todos.id = -n.old;
UPDATE events SET detail = jsonb_set(events.detail::jsonb, '{todo}', to_jsonb('T-' || n.new))::text
    FROM todo_numbers n WHERE events.kind = 'todo' AND events.detail::jsonb ->> 'todo' = n.old::text;
UPDATE events SET detail = jsonb_set(events.detail::jsonb, '{unblocked_by}', to_jsonb('to-do T-' || n.new))::text
    FROM todo_numbers n WHERE events.kind = 'decision' AND events.detail::jsonb ->> 'unblocked_by' = 'to-do ' || n.old;

-- +goose Down
-- The numbers stay: the older schema only asks that they differ between to-dos.
-- Events name them bare again, as the older release compares them.
LOCK TABLE todos IN ACCESS EXCLUSIVE MODE;
UPDATE events SET detail = jsonb_set(detail::jsonb, '{todo}', to_jsonb(substr(detail::jsonb ->> 'todo', 3)))::text
    WHERE kind = 'todo' AND detail::jsonb ->> 'todo' LIKE 'T-%';
UPDATE events SET detail = jsonb_set(detail::jsonb, '{unblocked_by}', to_jsonb('to-do ' || substr(detail::jsonb ->> 'unblocked_by', 9)))::text
    WHERE kind = 'decision' AND detail::jsonb ->> 'unblocked_by' LIKE 'to-do T-%';
ALTER TABLE todos ALTER COLUMN id DROP DEFAULT;
ALTER TABLE todos ALTER COLUMN id ADD GENERATED ALWAYS AS IDENTITY;
SELECT setval(pg_get_serial_sequence('todos', 'id'), COALESCE(MAX(id), 0) + 1, false) FROM todos;
