-- name: CreateAnalysisResult :one
INSERT INTO analysis_results (
    id,
    change_id,
    message_id,
    status
)
VALUES (
    sqlc.arg(id),
    sqlc.arg(change_id),
    sqlc.arg(message_id),
    'pending'
)
RETURNING
    id,
    structured_changes,
    status,
    created_at,
    updated_at;

-- name: LockAnalysisResult :one
SELECT
    c.branch_id,
    c.sequence_number AS change_sequence_number,
    c.created_at AS change_created_at,
    ar.id AS analysis_id,
    ar.status,
    c.raw_diff,
    cm.id AS commit_id
FROM analysis_results ar
JOIN changes c ON c.id = ar.change_id
JOIN branches b ON b.id = c.branch_id
JOIN workspaces w ON w.id = b.workspace_id
JOIN commits cm ON cm.change_id = c.id
WHERE c.id = sqlc.arg(change_id)
  AND w.user_id = sqlc.arg(user_id)
FOR UPDATE OF ar;

-- name: ResetAnalysisResult :one
UPDATE analysis_results
SET
    status = 'pending',
    structured_changes = NULL,
    message_id = sqlc.arg(message_id),
    updated_at = now()
WHERE id = sqlc.arg(analysis_id)
RETURNING
    id,
    status,
    created_at,
    updated_at;

-- name: ApplyAnalysisResult :one
UPDATE analysis_results ar
SET
    structured_changes = sqlc.narg(structured_changes)::jsonb,
    status = sqlc.arg(status)::generation_status,
    updated_at = now()
WHERE ar.id = sqlc.arg(analysis_id)
  AND ar.status = 'pending'
  AND ar.message_id = sqlc.arg(message_id)
RETURNING ar.change_id;

-- name: FailStalePendingAnalyses :one
WITH stale_analyses AS (
    UPDATE analysis_results
    SET status = 'failed',
        updated_at = now()
    WHERE status = 'pending'
      AND updated_at < sqlc.arg(cutoff)::timestamptz
    RETURNING change_id
), failed_commits AS (
    UPDATE commits
    SET status = 'failed',
        updated_at = now()
    WHERE status = 'pending'
      AND change_id IN (SELECT change_id FROM stale_analyses)
)
SELECT COUNT(*)::bigint FROM stale_analyses;
