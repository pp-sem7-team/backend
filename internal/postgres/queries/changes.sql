-- name: CreateChange :one
INSERT INTO changes (
    id,
    branch_id,
    sequence_number,
    raw_diff
)
VALUES (
    sqlc.arg(id),
    sqlc.arg(branch_id),
    (
        SELECT COALESCE(MAX(sequence_number), 0) + 1
        FROM changes
        WHERE branch_id = sqlc.arg(branch_id)
    ),
    sqlc.arg(raw_diff)
)
RETURNING
    id,
    branch_id,
    sequence_number,
    created_at;

-- name: GetChange :one
SELECT
    c.id,
    c.branch_id,
    c.sequence_number,
    c.created_at,
    ar.id AS analysis_id,
    ar.structured_changes,
    ar.status AS analysis_status,
    ar.created_at AS analysis_created_at,
    ar.updated_at AS analysis_updated_at,
    cm.id AS commit_id,
    cm.type AS commit_type,
    cm.scope AS commit_scope,
    cm.message AS commit_message,
    cm.is_edited_by_user AS commit_is_edited_by_user,
    cm.status AS commit_status,
    cm.created_at AS commit_created_at,
    cm.updated_at AS commit_updated_at
FROM changes c
JOIN branches b ON b.id = c.branch_id
JOIN workspaces w ON w.id = b.workspace_id
JOIN analysis_results ar ON ar.change_id = c.id
JOIN commits cm ON cm.change_id = c.id
WHERE c.id = sqlc.arg(id)
  AND w.user_id = sqlc.arg(user_id);

-- name: ListChangesByBranch :many
SELECT
    c.id,
    c.branch_id,
    c.sequence_number,
    c.created_at,
    ar.id AS analysis_id,
    ar.structured_changes,
    ar.status AS analysis_status,
    ar.created_at AS analysis_created_at,
    ar.updated_at AS analysis_updated_at,
    cm.id AS commit_id,
    cm.type AS commit_type,
    cm.scope AS commit_scope,
    cm.message AS commit_message,
    cm.is_edited_by_user AS commit_is_edited_by_user,
    cm.status AS commit_status,
    cm.created_at AS commit_created_at,
    cm.updated_at AS commit_updated_at
FROM changes c
JOIN branches b ON b.id = c.branch_id
JOIN workspaces w ON w.id = b.workspace_id
JOIN analysis_results ar ON ar.change_id = c.id
JOIN commits cm ON cm.change_id = c.id
WHERE b.id = sqlc.arg(branch_id)
  AND w.user_id = sqlc.arg(user_id)
ORDER BY c.sequence_number ASC
LIMIT sqlc.arg(page_limit)
OFFSET sqlc.arg(page_offset);

-- name: CountChangesByBranch :one
SELECT COUNT(*)::bigint
FROM changes c
JOIN branches b ON b.id = c.branch_id
JOIN workspaces w ON w.id = b.workspace_id
WHERE b.id = sqlc.arg(branch_id)
  AND w.user_id = sqlc.arg(user_id);

-- name: UpdateChangeRawDiff :exec
UPDATE changes
SET raw_diff = sqlc.arg(raw_diff)
WHERE id = sqlc.arg(change_id);

-- name: DeleteChange :execrows
WITH locked_analysis AS (
    SELECT ar.change_id
    FROM analysis_results ar
    JOIN changes c ON c.id = ar.change_id
    JOIN branches b ON b.id = c.branch_id
    JOIN workspaces w ON w.id = b.workspace_id
    WHERE c.id = sqlc.arg(change_id)
      AND w.user_id = sqlc.arg(user_id)
    FOR UPDATE OF ar
)
DELETE FROM changes c
USING locked_analysis
WHERE c.id = locked_analysis.change_id;
