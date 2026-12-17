-- name: EnsureFileUsage :exec
INSERT INTO file_storage_usage(owner_id) VALUES ($1) ON CONFLICT DO NOTHING;

-- name: ReserveFileBytes :execrows
UPDATE file_storage_usage SET used_bytes=used_bytes+sqlc.arg('size_bytes')::bigint
WHERE owner_id=sqlc.arg('owner_id') AND used_bytes<=sqlc.arg('quota')::bigint-sqlc.arg('size_bytes')::bigint;

-- name: ReleaseFileBytes :exec
UPDATE file_storage_usage SET used_bytes=used_bytes-$2 WHERE owner_id=$1;

-- name: GetFileUsage :one
SELECT coalesce((SELECT used_bytes FROM file_storage_usage WHERE owner_id=$1),0)::bigint AS used_bytes;

-- name: CreateStoredFile :one
INSERT INTO stored_files(id,owner_id,object_key,original_name,name,description,size_bytes,detected_mime,sha256,status)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'pending') RETURNING *;

-- name: GetStoredFile :one
SELECT * FROM stored_files WHERE id=$1 AND owner_id=$2 AND deleted_at IS NULL;

-- name: LockStoredFile :one
SELECT * FROM stored_files WHERE id=$1 AND owner_id=$2 FOR UPDATE;

-- name: ReadyStoredFile :one
UPDATE stored_files SET status='ready',updated_at=NOW()
WHERE id=$1 AND status='pending' RETURNING *;

-- name: MarkStoredFileDeleting :exec
UPDATE stored_files SET status='deleting',updated_at=NOW() WHERE id=$1 AND deleted_at IS NULL;

-- name: FinalizeStoredFileDeletion :execrows
UPDATE stored_files SET status='deleted',deleted_at=NOW(),updated_at=NOW()
WHERE id=$1 AND status='deleting';

-- name: UpdateStoredFile :one
UPDATE stored_files SET name=coalesce(sqlc.narg('name')::text,name),
 description=coalesce(sqlc.narg('description')::text,description),updated_at=NOW()
WHERE id=sqlc.arg('id') AND owner_id=sqlc.arg('owner_id') AND status='ready' RETURNING *;

-- name: ListFileCleanup :many
SELECT * FROM stored_files WHERE status='deleting' OR (status='pending' AND created_at<$1)
ORDER BY updated_at,id LIMIT 100;

-- name: ClaimFileCleanup :one
UPDATE stored_files SET status='deleting',updated_at=NOW()
WHERE id=$1 AND (status='deleting' OR (status='pending' AND created_at<$2)) RETURNING *;

-- name: CountStoredFiles :one
SELECT count(*) FROM stored_files
WHERE owner_id=sqlc.arg('owner_id') AND deleted_at IS NULL
 AND (sqlc.narg('search')::text IS NULL OR name ILIKE '%'||sqlc.narg('search')::text||'%' OR description ILIKE '%'||sqlc.narg('search')::text||'%')
 AND (sqlc.narg('mime')::text IS NULL OR detected_mime=sqlc.narg('mime')::text)
 AND (sqlc.narg('status')::text IS NULL OR status=sqlc.narg('status')::text);

-- name: ListStoredFilesByCreatedAt :many
SELECT * FROM stored_files
WHERE owner_id=sqlc.arg('owner_id') AND deleted_at IS NULL
 AND (sqlc.narg('search')::text IS NULL OR name ILIKE '%'||sqlc.narg('search')::text||'%' OR description ILIKE '%'||sqlc.narg('search')::text||'%')
 AND (sqlc.narg('mime')::text IS NULL OR detected_mime=sqlc.narg('mime')::text)
 AND (sqlc.narg('status')::text IS NULL OR status=sqlc.narg('status')::text)
ORDER BY CASE WHEN sqlc.arg('sort_dir')::text='asc' THEN created_at END ASC,
CASE WHEN sqlc.arg('sort_dir')::text='desc' THEN created_at END DESC,id DESC
LIMIT sqlc.arg('limit_count')::int OFFSET sqlc.arg('offset_count')::int;

-- name: ListStoredFilesByName :many
SELECT * FROM stored_files
WHERE owner_id=sqlc.arg('owner_id') AND deleted_at IS NULL
 AND (sqlc.narg('search')::text IS NULL OR name ILIKE '%'||sqlc.narg('search')::text||'%' OR description ILIKE '%'||sqlc.narg('search')::text||'%')
 AND (sqlc.narg('mime')::text IS NULL OR detected_mime=sqlc.narg('mime')::text)
 AND (sqlc.narg('status')::text IS NULL OR status=sqlc.narg('status')::text)
ORDER BY CASE WHEN sqlc.arg('sort_dir')::text='asc' THEN name END ASC,
CASE WHEN sqlc.arg('sort_dir')::text='desc' THEN name END DESC,id DESC
LIMIT sqlc.arg('limit_count')::int OFFSET sqlc.arg('offset_count')::int;

-- name: ListStoredFilesBySize :many
SELECT * FROM stored_files
WHERE owner_id=sqlc.arg('owner_id') AND deleted_at IS NULL
 AND (sqlc.narg('search')::text IS NULL OR name ILIKE '%'||sqlc.narg('search')::text||'%' OR description ILIKE '%'||sqlc.narg('search')::text||'%')
 AND (sqlc.narg('mime')::text IS NULL OR detected_mime=sqlc.narg('mime')::text)
 AND (sqlc.narg('status')::text IS NULL OR status=sqlc.narg('status')::text)
ORDER BY CASE WHEN sqlc.arg('sort_dir')::text='asc' THEN size_bytes END ASC,
CASE WHEN sqlc.arg('sort_dir')::text='desc' THEN size_bytes END DESC,id DESC
LIMIT sqlc.arg('limit_count')::int OFFSET sqlc.arg('offset_count')::int;

-- name: MarkDeletedAccountFiles :execrows
UPDATE stored_files SET status='deleting',updated_at=NOW()
WHERE id IN (
 SELECT f.id FROM stored_files f JOIN users u ON u.id=f.owner_id
 WHERE f.status='ready' AND u.deleted_at IS NOT NULL AND u.deleted_at<$1
 ORDER BY u.deleted_at,f.id LIMIT 100 FOR UPDATE OF f SKIP LOCKED
);
