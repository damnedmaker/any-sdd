-- +goose Up
-- What only a person can do for a spec.
CREATE TABLE todos (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id  TEXT NOT NULL,
    spec_id    BIGINT NOT NULL,
    title      TEXT NOT NULL,
    body       TEXT NOT NULL,
    state      TEXT NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'done', 'withdrawn')),
    note       TEXT NOT NULL DEFAULT '',
    tasks      TEXT NOT NULL DEFAULT '[]', -- JSON ids of the tasks that wait
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    done_by    TEXT NOT NULL DEFAULT '',
    done_at    TIMESTAMPTZ,
    FOREIGN KEY (tenant_id, spec_id) REFERENCES specs (tenant_id, id)
);
CREATE INDEX todos_spec ON todos (tenant_id, spec_id);

-- +goose Down
DROP TABLE todos;
