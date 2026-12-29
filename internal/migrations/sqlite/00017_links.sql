-- +goose Up
-- A typed URL on a spec (task_id 0) or one of its tasks, as its writer claims it.
CREATE TABLE links (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id  TEXT NOT NULL,
    spec_id    INTEGER NOT NULL,
    task_id    INTEGER NOT NULL DEFAULT 0,
    kind       TEXT NOT NULL CHECK (kind IN ('pull_request', 'commit', 'ci_run', 'release', 'issue')),
    url        TEXT NOT NULL,
    created_by TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    UNIQUE (tenant_id, spec_id, task_id, url),
    FOREIGN KEY (tenant_id, spec_id) REFERENCES specs (tenant_id, id)
);

-- +goose Down
DROP TABLE links;
