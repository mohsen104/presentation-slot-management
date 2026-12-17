-- name: CreateItem :one
INSERT INTO items (id, name, description, active) VALUES ($1, $2, $3, $4) RETURNING *;

-- name: GetItem :one
SELECT * FROM items WHERE id = $1 AND deleted_at IS NULL;

-- name: UpdateItem :one
UPDATE items SET name = coalesce(sqlc.narg('name')::text, name),
 description = coalesce(sqlc.narg('description')::text, description),
 active = coalesce(sqlc.narg('active')::boolean, active), updated_at = NOW()
WHERE id = sqlc.arg('id') AND deleted_at IS NULL RETURNING *;

-- name: DeleteItem :execrows
UPDATE items SET deleted_at = NOW(), updated_at = NOW() WHERE id = $1 AND deleted_at IS NULL;

-- name: CountItems :one
SELECT COUNT(*) FROM items
WHERE deleted_at IS NULL
 AND (sqlc.narg('search')::text IS NULL OR name ILIKE '%' || sqlc.narg('search')::text || '%' OR description ILIKE '%' || sqlc.narg('search')::text || '%')
 AND (sqlc.narg('active')::boolean IS NULL OR active = sqlc.narg('active')::boolean);

-- name: ListItemsByCreatedAt :many
SELECT * FROM items
WHERE deleted_at IS NULL
 AND (sqlc.narg('search')::text IS NULL OR name ILIKE '%' || sqlc.narg('search')::text || '%' OR description ILIKE '%' || sqlc.narg('search')::text || '%')
 AND (sqlc.narg('active')::boolean IS NULL OR active = sqlc.narg('active')::boolean)
ORDER BY
 CASE WHEN sqlc.arg('sort_dir')::text = 'asc' THEN created_at END ASC,
 CASE WHEN sqlc.arg('sort_dir')::text = 'desc' THEN created_at END DESC,
 id DESC
LIMIT sqlc.arg('limit_count')::int OFFSET sqlc.arg('offset_count')::int;

-- name: ListItemsByName :many
SELECT * FROM items
WHERE deleted_at IS NULL
 AND (sqlc.narg('search')::text IS NULL OR name ILIKE '%' || sqlc.narg('search')::text || '%' OR description ILIKE '%' || sqlc.narg('search')::text || '%')
 AND (sqlc.narg('active')::boolean IS NULL OR active = sqlc.narg('active')::boolean)
ORDER BY
 CASE WHEN sqlc.arg('sort_dir')::text = 'asc' THEN name END ASC,
 CASE WHEN sqlc.arg('sort_dir')::text = 'desc' THEN name END DESC,
 id DESC
LIMIT sqlc.arg('limit_count')::int OFFSET sqlc.arg('offset_count')::int;
