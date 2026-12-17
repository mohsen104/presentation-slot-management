-- name: CreateRefreshToken :one
INSERT INTO refresh_tokens (id, user_id, family_id, token_hash, status, expires_at)
VALUES ($1, $2, $3, $4, 'active', $5)
RETURNING *;

-- name: GetRefreshTokenByHashForUpdate :one
SELECT * FROM refresh_tokens
WHERE token_hash = $1
FOR UPDATE;

-- name: ConsumeRefreshToken :exec
UPDATE refresh_tokens
SET
    status = 'consumed',
    consumed_at = NOW(),
    replaced_by = $2,
    updated_at = NOW()
WHERE id = $1;

-- name: RevokeRefreshTokenFamily :execrows
UPDATE refresh_tokens
SET
    status = 'revoked',
    revoked_at = NOW(),
    updated_at = NOW()
WHERE family_id = $1 AND status = 'active';

-- name: RevokeAllUserRefreshTokens :execrows
UPDATE refresh_tokens
SET
    status = 'revoked',
    revoked_at = NOW(),
    updated_at = NOW()
WHERE user_id = $1 AND status = 'active';

-- name: GetRefreshTokenByHash :one
SELECT * FROM refresh_tokens WHERE token_hash=$1;
