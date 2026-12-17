-- name: IsPresentationOrganizer :one
SELECT EXISTS (SELECT 1 FROM presentation_organizers WHERE user_id = $1);

-- name: GrantPresentationOrganizer :execrows
INSERT INTO presentation_organizers (user_id)
SELECT id FROM users WHERE users.email = $1 AND deleted_at IS NULL
ON CONFLICT (user_id) DO UPDATE SET user_id = EXCLUDED.user_id;

-- name: RevokePresentationOrganizer :execrows
DELETE FROM presentation_organizers
WHERE user_id IN (SELECT id FROM users WHERE users.email = $1);
