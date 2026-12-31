-- name: RunningTurn :one
SELECT t.id, CAST(t.tainted OR s.tainted AS BOOLEAN) AS tainted
FROM turns t JOIN sessions s ON s.id = t.session_id WHERE t.status = 'running';

-- name: TaintTurn :exec
UPDATE turns SET tainted = 1 WHERE id = sqlc.arg('id');

-- name: TaintSessionOfTurn :exec
UPDATE sessions SET tainted = 1 WHERE id = (SELECT session_id FROM turns WHERE turns.id = sqlc.arg('id'));

-- name: InsertAction :one
INSERT INTO actions (turn_id, tool, account, payload, payload_sha256, preview, grant_id, mode, reason, tainted, status,
    expires_at, result, created_at, updated_at)
VALUES (sqlc.arg('turn_id'), sqlc.arg('tool'), sqlc.arg('account'), sqlc.arg('payload'), sqlc.arg('payload_sha256'),
    sqlc.arg('preview'), sqlc.arg('grant_id'), sqlc.arg('mode'), sqlc.arg('reason'), sqlc.arg('tainted'), sqlc.arg('status'),
    sqlc.arg('expires_at'), sqlc.arg('result'), sqlc.arg('now'), sqlc.arg('now'))
RETURNING *;

-- name: InsertActionEvent :exec
INSERT INTO action_events (action_id, status, actor, detail, created_at)
VALUES (sqlc.arg('action_id'), sqlc.arg('status'), sqlc.arg('actor'), sqlc.arg('detail'), sqlc.arg('now'));

-- name: GetAction :one
SELECT * FROM actions WHERE id = sqlc.arg('id');

-- Only the revision the owner saw can move out of waiting.
-- name: SettleAction :execrows
UPDATE actions SET status = sqlc.arg('status'), updated_at = sqlc.arg('now')
WHERE id = sqlc.arg('id') AND revision = sqlc.arg('revision') AND status = 'waiting';

-- name: ReviseAction :execrows
UPDATE actions SET payload = sqlc.arg('payload'), payload_sha256 = sqlc.arg('payload_sha256'), preview = sqlc.arg('preview'),
    revision = revision + 1, telegram_msg_id = NULL, updated_at = sqlc.arg('now')
WHERE id = sqlc.arg('id') AND revision = sqlc.arg('revision') AND status = 'waiting';

-- Returns no row while /stop is in force.
-- name: ClaimAction :one
UPDATE actions SET status = 'running', updated_at = sqlc.arg('now')
WHERE id = (SELECT a.id FROM actions a WHERE a.status = 'approved' ORDER BY a.id LIMIT 1)
  AND NOT EXISTS (SELECT 1 FROM state WHERE key = 'frozen')
RETURNING *;

-- name: FinishAction :execrows
UPDATE actions SET status = sqlc.arg('status'), result = sqlc.arg('result'), updated_at = sqlc.arg('now')
WHERE id = sqlc.arg('id') AND status = 'running';

-- name: ActionsByStatus :many
SELECT * FROM actions WHERE status = sqlc.arg('status') ORDER BY id;

-- name: OverdueActions :many
SELECT * FROM actions WHERE status = 'waiting' AND expires_at <= sqlc.arg('now') ORDER BY id;

-- name: ExpireAction :execrows
UPDATE actions SET status = 'expired', updated_at = sqlc.arg('now') WHERE id = sqlc.arg('id') AND status = 'waiting';

-- name: CancelAction :execrows
UPDATE actions SET status = 'cancelled', result = sqlc.arg('result'), announced_at = sqlc.arg('announced_at'), updated_at = sqlc.arg('now')
WHERE id = sqlc.arg('id') AND status IN ('waiting', 'approved');

-- name: ActionsWithoutCard :many
SELECT * FROM actions WHERE status = 'waiting' AND telegram_msg_id IS NULL ORDER BY id;

-- name: SetActionCard :exec
UPDATE actions SET telegram_msg_id = sqlc.arg('telegram_msg_id') WHERE id = sqlc.arg('id');

-- name: UnannouncedActions :many
SELECT * FROM actions WHERE status IN ('done', 'failed', 'unknown', 'expired') AND announced_at IS NULL ORDER BY id;

-- name: MarkActionAnnounced :exec
UPDATE actions SET announced_at = sqlc.arg('now') WHERE id = sqlc.arg('id');

-- name: CountGrantUse :one
SELECT count(*) FROM actions
WHERE grant_id = sqlc.arg('grant_id') AND created_at >= sqlc.arg('since') AND status NOT IN ('rejected', 'cancelled', 'expired');

-- name: ActionsSince :many
SELECT * FROM actions WHERE created_at >= sqlc.arg('since') ORDER BY id DESC;

-- name: InsertDecision :execrows
INSERT INTO decisions (source, source_ref, kind, question, facts, options, recommended, banana_pick, dialog, dialog_by, tainted, created_at)
VALUES (sqlc.arg('source'), sqlc.arg('source_ref'), sqlc.arg('kind'), sqlc.arg('question'), sqlc.arg('facts'), sqlc.arg('options'),
    sqlc.arg('recommended'), sqlc.arg('banana_pick'), sqlc.arg('dialog'), sqlc.arg('dialog_by'), sqlc.arg('tainted'), sqlc.arg('now'))
ON CONFLICT (source, source_ref) DO NOTHING;

-- name: ChooseDecision :execrows
UPDATE decisions SET chosen = sqlc.arg('chosen'), chosen_at = sqlc.arg('now')
WHERE source = sqlc.arg('source') AND source_ref = sqlc.arg('source_ref') AND chosen_at IS NULL;

-- name: GetDecision :one
SELECT * FROM decisions WHERE source = sqlc.arg('source') AND source_ref = sqlc.arg('source_ref');
