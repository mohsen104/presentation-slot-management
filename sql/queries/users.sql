-- name: CreateUser :one
INSERT INTO users (id, name, email, password_hash)
VALUES ($1, $2, $3, sqlc.arg('password_hash')::text)
RETURNING *;

-- name: UpdateUser :one
UPDATE users
SET
    name = COALESCE(sqlc.narg('name')::text, name),
    email = COALESCE(sqlc.narg('email')::text, email),
    password_hash = COALESCE(sqlc.narg('password_hash')::text, password_hash),
    updated_at = NOW()
WHERE id = sqlc.arg('id') AND deleted_at IS NULL
RETURNING *;

-- name: DeleteUser :execrows
UPDATE users
SET deleted_at = NOW()
WHERE id = $1 AND deleted_at IS NULL;

-- name: GetAllUsers :many
SELECT *
FROM users
WHERE deleted_at IS NULL
ORDER BY id DESC
LIMIT $1 OFFSET $2;

-- name: GetUserByID :one
SELECT * FROM users
WHERE id = $1 AND deleted_at IS NULL;

-- name: GetUserByName :one
SELECT * FROM users
WHERE name = $1 AND deleted_at IS NULL;

-- name: GetUserByEmail :one
SELECT * FROM users
WHERE email = $1 AND deleted_at IS NULL;

-- name: CountUsers :one
SELECT COUNT(*)
FROM users
WHERE deleted_at IS NULL
  AND (
    sqlc.narg('search')::text IS NULL
    OR name  ILIKE '%' || sqlc.narg('search')::text || '%'
    OR email ILIKE '%' || sqlc.narg('search')::text || '%'
  );

-- name: ListUsersByCreatedAt :many
SELECT *
FROM users
WHERE deleted_at IS NULL
  AND (
    sqlc.narg('search')::text IS NULL
    OR name  ILIKE '%' || sqlc.narg('search')::text || '%'
    OR email ILIKE '%' || sqlc.narg('search')::text || '%'
  )
ORDER BY
  CASE WHEN sqlc.arg('sort_dir')::text = 'asc'  THEN created_at END ASC,
  CASE WHEN sqlc.arg('sort_dir')::text = 'desc' THEN created_at END DESC,
  id DESC
LIMIT sqlc.arg('limit_count') OFFSET sqlc.arg('offset_count');

-- name: ListUsersByName :many
SELECT *
FROM users
WHERE deleted_at IS NULL
  AND (
    sqlc.narg('search')::text IS NULL
    OR name  ILIKE '%' || sqlc.narg('search')::text || '%'
    OR email ILIKE '%' || sqlc.narg('search')::text || '%'
  )
ORDER BY
  CASE WHEN sqlc.arg('sort_dir')::text = 'asc'  THEN name END ASC,
  CASE WHEN sqlc.arg('sort_dir')::text = 'desc' THEN name END DESC,
  id DESC
LIMIT sqlc.arg('limit_count') OFFSET sqlc.arg('offset_count');

-- name: ListUsersByEmail :many
SELECT *
FROM users
WHERE deleted_at IS NULL
  AND (
    sqlc.narg('search')::text IS NULL
    OR name  ILIKE '%' || sqlc.narg('search')::text || '%'
    OR email ILIKE '%' || sqlc.narg('search')::text || '%'
  )
ORDER BY
  CASE WHEN sqlc.arg('sort_dir')::text = 'asc'  THEN email END ASC,
  CASE WHEN sqlc.arg('sort_dir')::text = 'desc' THEN email END DESC,
  id DESC
LIMIT sqlc.arg('limit_count') OFFSET sqlc.arg('offset_count');

-- name: LockUserByID :one
SELECT * FROM users WHERE id = $1 AND deleted_at IS NULL FOR UPDATE;

-- name: RevokeUserSessions :execrows
UPDATE refresh_tokens SET status='revoked',revoked_at=NOW(),updated_at=NOW()
WHERE user_id=$1 AND status='active';

-- name: SeedUserIfAbsent :execrows
INSERT INTO users(id,name,email,password_hash)
VALUES($1,$2,$3,sqlc.arg('password_hash')::text)
ON CONFLICT(email) DO NOTHING;
