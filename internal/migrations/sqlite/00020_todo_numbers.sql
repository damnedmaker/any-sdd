-- +goose Up
-- To-dos are numbered T-n from the counter of the tasks, so a number is one or
-- the other. Existing to-dos get new numbers, and the events naming them follow.
INSERT INTO sqlite_sequence (name, seq) SELECT 'tasks', 0 WHERE NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name = 'tasks');
CREATE TEMPORARY TABLE todo_numbers AS
    SELECT id AS old, (SELECT seq FROM sqlite_sequence WHERE name = 'tasks') + row_number() OVER (ORDER BY id) AS new FROM todos;
UPDATE sqlite_sequence SET seq = seq + (SELECT COUNT(*) FROM todo_numbers) WHERE name = 'tasks';
-- through negative ids, as old and new numbers overlap
UPDATE todos SET id = -id;
UPDATE todos SET id = (SELECT new FROM todo_numbers WHERE old = -todos.id);
UPDATE events SET detail = json_set(detail, '$.todo', (SELECT 'T-' || new FROM todo_numbers WHERE CAST(old AS TEXT) = json_extract(events.detail, '$.todo')))
    WHERE kind = 'todo' AND json_extract(detail, '$.todo') IN (SELECT CAST(old AS TEXT) FROM todo_numbers);
UPDATE events SET detail = json_set(detail, '$.unblocked_by', (SELECT 'to-do T-' || new FROM todo_numbers WHERE 'to-do ' || old = json_extract(events.detail, '$.unblocked_by')))
    WHERE kind = 'decision' AND json_extract(detail, '$.unblocked_by') IN (SELECT 'to-do ' || old FROM todo_numbers);
DROP TABLE todo_numbers;

-- +goose Down
-- The numbers stay: the older schema only asks that they differ between to-dos.
-- Its own counter moves past them.
UPDATE sqlite_sequence SET seq = MAX(seq, (SELECT COALESCE(MAX(id), 0) FROM todos)) WHERE name = 'todos';
