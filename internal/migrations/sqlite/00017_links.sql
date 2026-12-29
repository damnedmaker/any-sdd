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

-- What any-sdd has written on a linked issue. It has no spec, so that it
-- survives the removal of the link and the label can still be taken off.
CREATE TABLE issue_updates (
    tenant_id       TEXT NOT NULL,
    issue           TEXT NOT NULL, -- host/repository#number
    labels          TEXT NOT NULL, -- comma separated: the labels that may be on the issue
    attempts        INTEGER NOT NULL DEFAULT 0, -- 0 once the labels are confirmed
    next_attempt_at INTEGER NOT NULL DEFAULT 0, -- unix milliseconds
    last_error      TEXT NOT NULL DEFAULT '',
    updated_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    PRIMARY KEY (tenant_id, issue)
);

-- +goose Down
DROP TABLE issue_updates;
DROP TABLE links;
