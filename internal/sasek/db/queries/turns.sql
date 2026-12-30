-- name: OpenSession :one
SELECT * FROM sessions
WHERE closed_at IS NULL AND topic_id = sqlc.arg('topic_id') AND last_at >= sqlc.arg('since')
ORDER BY id DESC LIMIT 1;

-- name: InsertSession :one
INSERT INTO sessions (topic_id, started_at, last_at)
VALUES (sqlc.arg('topic_id'), sqlc.arg('now'), sqlc.arg('now'))
RETURNING *;

-- name: TouchSession :exec
UPDATE sessions SET last_at = sqlc.arg('now') WHERE id = sqlc.arg('id');

-- name: CloseSessions :execrows
UPDATE sessions SET closed_at = sqlc.arg('now')
WHERE closed_at IS NULL AND topic_id = sqlc.arg('topic_id');

-- name: InsertTurn :one
INSERT INTO turns (session_id, kind, input, chat_id, message_id, created_at)
VALUES (sqlc.arg('session_id'), sqlc.arg('kind'), sqlc.arg('input'), sqlc.arg('chat_id'), sqlc.arg('message_id'), sqlc.arg('now'))
RETURNING *;

-- name: GetTurn :one
SELECT * FROM turns WHERE id = sqlc.arg('id');

-- name: CountTurns :one
SELECT count(*) FROM turns WHERE status = sqlc.arg('status');

-- Returns no row when nothing waits or another turn is running.
-- name: ClaimTurn :one
UPDATE turns SET status = 'running', attempts = attempts + 1, started_at = sqlc.arg('now'),
    lease_until = sqlc.arg('lease_until'), model = sqlc.arg('model'), profile = sqlc.arg('profile')
WHERE id = (SELECT t.id FROM turns t WHERE t.status = 'queued' ORDER BY t.id LIMIT 1)
  AND NOT EXISTS (SELECT 1 FROM turns r WHERE r.status = 'running')
RETURNING *;

-- name: ExtendTurn :execrows
UPDATE turns SET lease_until = sqlc.arg('lease_until')
WHERE id = sqlc.arg('id') AND status = 'running' AND attempts = sqlc.arg('attempt');

-- name: FinishTurn :execrows
UPDATE turns SET status = sqlc.arg('status'), output = sqlc.arg('output'), error = sqlc.arg('error'),
    finished_at = sqlc.arg('now'), lease_until = NULL
WHERE id = sqlc.arg('id') AND status = 'running' AND attempts = sqlc.arg('attempt');

-- name: RequeueTurn :execrows
UPDATE turns SET status = 'queued', error = sqlc.arg('error'), lease_until = NULL
WHERE id = sqlc.arg('id') AND status = 'running' AND attempts = sqlc.arg('attempt');

-- name: ExpiredTurns :many
SELECT * FROM turns WHERE status = 'running' AND lease_until < sqlc.arg('now');

-- name: UndeliveredTurns :many
SELECT * FROM turns WHERE status IN ('done', 'failed') AND delivered_at IS NULL ORDER BY id;

-- name: MarkTurnDelivered :exec
UPDATE turns SET delivered_at = sqlc.arg('now') WHERE id = sqlc.arg('id');

-- name: TurnsSince :many
SELECT * FROM turns WHERE created_at >= sqlc.arg('since') ORDER BY id DESC LIMIT 30;

-- name: GetState :one
SELECT value FROM state WHERE key = sqlc.arg('key');

-- name: SetState :exec
INSERT INTO state (key, value, updated_at) VALUES (sqlc.arg('key'), sqlc.arg('value'), sqlc.arg('now'))
ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at;

-- name: DeleteState :execrows
DELETE FROM state WHERE key = sqlc.arg('key') AND value = sqlc.arg('value');
