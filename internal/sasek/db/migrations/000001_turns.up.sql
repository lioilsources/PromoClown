CREATE TABLE sessions (
    id         INTEGER PRIMARY KEY,
    topic_id   INTEGER NOT NULL DEFAULT 0,
    tainted    BOOLEAN NOT NULL DEFAULT 0,
    started_at TEXT NOT NULL,
    last_at    TEXT NOT NULL,
    closed_at  TEXT
);

CREATE TABLE turns (
    id            INTEGER PRIMARY KEY,
    session_id    INTEGER NOT NULL REFERENCES sessions (id),
    kind          TEXT NOT NULL CHECK (kind IN ('chat', 'reader', 'job', 'continue')),
    input         TEXT NOT NULL,
    tainted       BOOLEAN NOT NULL DEFAULT 0,
    status        TEXT NOT NULL DEFAULT 'queued'
                  CHECK (status IN ('queued', 'running', 'done', 'failed', 'cancelled')),
    model         TEXT NOT NULL DEFAULT '',
    profile       TEXT NOT NULL DEFAULT '',
    output        TEXT NOT NULL DEFAULT '',
    error         TEXT NOT NULL DEFAULT '',
    attempts      INTEGER NOT NULL DEFAULT 0,
    lease_until   TEXT,
    -- The Telegram message this turn answers.
    chat_id       INTEGER NOT NULL DEFAULT 0,
    message_id    INTEGER NOT NULL DEFAULT 0,
    created_at    TEXT NOT NULL,
    started_at    TEXT,
    finished_at   TEXT,
    delivered_at  TEXT
);
-- One running turn at a time: the server, not the CLI, knows which turn a tool call belongs to.
CREATE UNIQUE INDEX turns_one_running ON turns (status) WHERE status = 'running';
CREATE INDEX turns_queue ON turns (status, id);

-- Small facts that must survive a restart, e.g. the day of the last brief.
CREATE TABLE state (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
