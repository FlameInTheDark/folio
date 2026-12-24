-- name: CreateNotification :one
INSERT INTO notifications (id, user_id, type, title, body, data, dedupe_key)
VALUES (@id::bigint, @user_id::bigint, @type::text, @title::text, @body::text, @data::jsonb, sqlc.narg('dedupe_key')::text)
ON CONFLICT (user_id, dedupe_key) WHERE dedupe_key IS NOT NULL DO NOTHING
RETURNING *;

-- name: ListNotifications :many
SELECT *
FROM notifications
WHERE user_id = @user_id::bigint
  AND (@before_id::bigint = 0 OR id < @before_id::bigint)
ORDER BY created_at DESC, id DESC
LIMIT @page_size::int;

-- name: CountUnreadNotifications :one
SELECT count(*)::bigint
FROM notifications
WHERE user_id = @user_id::bigint
  AND read_at IS NULL;

-- name: MarkNotificationRead :one
UPDATE notifications
SET read_at = COALESCE(read_at, now())
WHERE id = @id::bigint
  AND user_id = @user_id::bigint
RETURNING *;

-- name: MarkAllNotificationsRead :execrows
UPDATE notifications
SET read_at = now()
WHERE user_id = @user_id::bigint
  AND read_at IS NULL;

-- name: DeleteNotification :execrows
DELETE FROM notifications
WHERE id = @id::bigint
  AND user_id = @user_id::bigint;

-- name: ClearNotifications :execrows
DELETE FROM notifications
WHERE user_id = @user_id::bigint;

-- name: DeleteExpiredNotifications :execrows
DELETE FROM notifications
WHERE created_at < @before::timestamptz;

-- name: ListCalendarNotificationOwners :many
SELECT owner_id AS user_id
FROM calendars
UNION
SELECT grantee_user_id AS user_id
FROM calendar_shares;
