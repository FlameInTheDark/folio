-- name: GetUserSettings :one
SELECT *
FROM user_settings
WHERE user_id = $1
LIMIT 1;

-- name: SetUserSettings :one
INSERT INTO user_settings (user_id, settings, version)
VALUES ($1, $2, 0)
ON CONFLICT(user_id) DO UPDATE
SET settings = EXCLUDED.settings,
    version = user_settings.version + 1
RETURNING *;
