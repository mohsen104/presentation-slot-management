-- name: InsertNotification :one
INSERT INTO notifications(id,title,body,type,priority,data,source,created_by,expires_at,idempotency_key,request_hash)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
ON CONFLICT(idempotency_key) DO NOTHING RETURNING *;

-- name: NotificationByKey :one
SELECT * FROM notifications WHERE idempotency_key=$1;

-- name: NotificationByID :one
SELECT * FROM notifications WHERE id=$1;

-- name: InsertNotificationRecipients :execrows
INSERT INTO notification_recipients(id,notification_id,user_id)
SELECT gen_random_uuid(),sqlc.arg('notification_id')::uuid,u.id FROM users u
WHERE u.id=ANY(sqlc.arg('user_ids')::uuid[]) AND u.deleted_at IS NULL ORDER BY u.id;

-- name: ActiveNotificationUsers :many
SELECT id FROM users WHERE id=ANY($1::uuid[]) AND deleted_at IS NULL ORDER BY id;

-- name: AllActiveNotificationUsers :many
SELECT id FROM users WHERE deleted_at IS NULL ORDER BY id LIMIT $1;

-- name: NotificationAccountActive :one
SELECT EXISTS(SELECT 1 FROM users WHERE id=$1 AND deleted_at IS NULL);

-- name: ListInbox :many
SELECT n.*,r.id AS recipient_id,r.read_at,r.deleted_at,r.created_at AS received_at
FROM notification_recipients r JOIN notifications n ON n.id=r.notification_id
WHERE r.user_id=sqlc.arg('user_id') AND r.deleted_at IS NULL
AND (n.expires_at IS NULL OR n.expires_at>NOW())
AND (sqlc.narg('unread')::boolean IS NULL OR (r.read_at IS NULL)=sqlc.narg('unread')::boolean)
AND (sqlc.narg('type')::text IS NULL OR n.type=sqlc.narg('type')::text)
AND (sqlc.narg('source')::text IS NULL OR n.source=sqlc.narg('source')::text)
AND (sqlc.narg('before_time')::timestamptz IS NULL OR (r.created_at,r.id)<(sqlc.narg('before_time')::timestamptz,sqlc.narg('before_id')::uuid))
ORDER BY r.created_at DESC,r.id DESC LIMIT sqlc.arg('page_limit');

-- name: GetInboxNotification :one
SELECT n.*,r.id AS recipient_id,r.read_at,r.deleted_at,r.created_at AS received_at
FROM notification_recipients r JOIN notifications n ON n.id=r.notification_id
WHERE n.id=$1 AND r.user_id=$2 AND (n.expires_at IS NULL OR n.expires_at>NOW());

-- name: CountUnreadNotifications :one
SELECT count(*) FROM notification_recipients r JOIN notifications n ON n.id=r.notification_id
WHERE r.user_id=$1 AND r.read_at IS NULL AND r.deleted_at IS NULL
AND (n.expires_at IS NULL OR n.expires_at>NOW());

-- name: SetNotificationRead :execrows
UPDATE notification_recipients r SET read_at=CASE WHEN sqlc.arg('read')::boolean THEN NOW() ELSE NULL END
FROM notifications n WHERE n.id=r.notification_id AND r.user_id=sqlc.arg('user_id') AND n.id=sqlc.arg('notification_id')
AND r.deleted_at IS NULL AND (n.expires_at IS NULL OR n.expires_at>NOW())
AND (r.read_at IS NULL)=sqlc.arg('read')::boolean;

-- name: MarkNotificationsRead :execrows
UPDATE notification_recipients r SET read_at=NOW() FROM notifications n
WHERE n.id=r.notification_id AND r.user_id=sqlc.arg('user_id') AND r.deleted_at IS NULL AND r.read_at IS NULL
AND (n.expires_at IS NULL OR n.expires_at>NOW())
AND (sqlc.arg('all')::boolean OR n.id=ANY(sqlc.arg('notification_ids')::uuid[]));

-- name: CountOwnedNotifications :one
SELECT count(*) FROM notification_recipients r JOIN notifications n ON n.id=r.notification_id
WHERE r.user_id=$1 AND n.id=ANY($2::uuid[]) AND r.deleted_at IS NULL
AND (n.expires_at IS NULL OR n.expires_at>NOW());

-- name: DeleteInboxNotifications :execrows
UPDATE notification_recipients r SET deleted_at=NOW() FROM notifications n
WHERE n.id=r.notification_id AND r.user_id=sqlc.arg('user_id') AND r.deleted_at IS NULL
AND (n.expires_at IS NULL OR n.expires_at>NOW())
AND (sqlc.arg('all')::boolean OR n.id=sqlc.arg('notification_id')::uuid);

-- name: ListSentNotifications :many
SELECT * FROM notifications
WHERE (sqlc.narg('before_time')::timestamptz IS NULL OR (created_at,id)<(sqlc.narg('before_time')::timestamptz,sqlc.narg('before_id')::uuid))
ORDER BY created_at DESC,id DESC LIMIT sqlc.arg('page_limit');

-- name: ListNotificationRecipients :many
SELECT * FROM notification_recipients WHERE notification_id=$1
AND (sqlc.narg('before_time')::timestamptz IS NULL OR (created_at,id)<(sqlc.narg('before_time')::timestamptz,sqlc.narg('before_id')::uuid))
ORDER BY created_at DESC,id DESC LIMIT sqlc.arg('page_limit');

-- name: PurgeOldNotifications :execrows
DELETE FROM notifications WHERE id IN (SELECT old.id FROM notifications old WHERE old.created_at<$1 ORDER BY old.created_at,old.id LIMIT 1000);
