CREATE TABLE actions (
    id              INTEGER PRIMARY KEY,
    turn_id         INTEGER REFERENCES turns (id),
    tool            TEXT NOT NULL,
    account         TEXT NOT NULL DEFAULT '',
    payload         TEXT NOT NULL,
    payload_sha256  TEXT NOT NULL,
    preview         TEXT NOT NULL,
    revision        INTEGER NOT NULL DEFAULT 1,
    grant_id        TEXT NOT NULL DEFAULT '',
    mode            TEXT NOT NULL CHECK (mode IN ('deny', 'ask', 'delay', 'notify', 'auto')),
    -- Why it was denied, or why it is stricter than its grant.
    reason          TEXT NOT NULL DEFAULT '',
    tainted         BOOLEAN NOT NULL DEFAULT 0,
    status          TEXT NOT NULL CHECK (status IN ('proposed', 'waiting', 'delayed', 'approved', 'running',
                    'done', 'failed', 'unknown', 'rejected', 'cancelled', 'expired')),
    expires_at      TEXT,
    result          TEXT NOT NULL DEFAULT '',
    telegram_msg_id INTEGER,
    -- When the owner was told how it ended.
    announced_at    TEXT,
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);
CREATE INDEX actions_status ON actions (status, id);
CREATE INDEX actions_created ON actions (created_at);

CREATE TABLE action_events (
    id         INTEGER PRIMARY KEY,
    action_id  INTEGER NOT NULL REFERENCES actions (id),
    status     TEXT NOT NULL,
    actor      TEXT NOT NULL,
    detail     TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
CREATE INDEX action_events_action ON action_events (action_id);

CREATE TABLE decisions (
    id           INTEGER PRIMARY KEY,
    source       TEXT NOT NULL,              -- action | post | broker | session | pr | grant
    source_ref   TEXT NOT NULL,
    kind         TEXT NOT NULL,              -- template key
    question     TEXT NOT NULL,
    facts        TEXT NOT NULL,              -- JSON; the only numbers and names the dialogue may use
    options      TEXT NOT NULL,              -- JSON: [{key,label,effect,reversible}]
    recommended  TEXT NOT NULL DEFAULT '',   -- option key, '' = the pineapple does not know
    banana_pick  TEXT NOT NULL DEFAULT '',
    dialog       TEXT NOT NULL DEFAULT '',   -- JSON: [{who,text}]
    dialog_by    TEXT NOT NULL DEFAULT 'none' CHECK (dialog_by IN ('none', 'template', 'model')),
    tainted      BOOLEAN NOT NULL DEFAULT 0,
    chosen       TEXT NOT NULL DEFAULT '',
    created_at   TEXT NOT NULL,
    chosen_at    TEXT,
    UNIQUE (source, source_ref),
    -- Foreign text must never put arguments into the pineapple's mouth.
    CHECK (NOT (tainted AND dialog_by = 'model'))
);
CREATE INDEX decisions_open ON decisions (chosen_at, created_at);
