-- name: ListCalendarsForUser :many
SELECT c.id,
       c.owner_id,
       c.uri_name,
       c.name,
       c.description,
       c.color,
       c.timezone,
       c.transparent,
       c.is_default,
       c.change_seq,
       c.ctag,
       c.dead_props,
       c.created_at,
       c.updated_at,
       CASE WHEN c.owner_id = @user_id::bigint THEN 'owner' ELSE s.role END AS role,
       c.owner_id = @user_id::bigint AS is_owner,
       COALESCE(NULLIF(p.color_override, ''), c.color) AS effective_color,
       COALESCE(p.hidden, false) AS hidden,
       COALESCE(p.position, 0) AS position,
       u.name AS owner_name,
       u.email AS owner_email
FROM calendars c
JOIN users u ON u.id = c.owner_id
LEFT JOIN calendar_shares s ON s.calendar_id = c.id AND s.grantee_user_id = @user_id::bigint
LEFT JOIN calendar_preferences p ON p.calendar_id = c.id AND p.user_id = @user_id::bigint
WHERE c.owner_id = @user_id::bigint OR s.grantee_user_id = @user_id::bigint
ORDER BY (c.owner_id = @user_id::bigint) DESC, COALESCE(p.position, 0) ASC, c.name ASC, c.id ASC;

-- name: GetCalendarAccess :one
SELECT c.id,
       c.owner_id,
       c.uri_name,
       c.name,
       c.description,
       c.color,
       c.timezone,
       c.transparent,
       c.is_default,
       c.change_seq,
       c.ctag,
       c.dead_props,
       c.created_at,
       c.updated_at,
       CASE WHEN c.owner_id = @user_id::bigint THEN 'owner' ELSE s.role END AS role,
       c.owner_id = @user_id::bigint AS is_owner,
       COALESCE(NULLIF(p.color_override, ''), c.color) AS effective_color,
       COALESCE(p.hidden, false) AS hidden,
       COALESCE(p.position, 0) AS position,
       u.name AS owner_name,
       u.email AS owner_email
FROM calendars c
JOIN users u ON u.id = c.owner_id
LEFT JOIN calendar_shares s ON s.calendar_id = c.id AND s.grantee_user_id = @user_id::bigint
LEFT JOIN calendar_preferences p ON p.calendar_id = c.id AND p.user_id = @user_id::bigint
WHERE c.id = @calendar_id::bigint
  AND (c.owner_id = @user_id::bigint OR s.grantee_user_id = @user_id::bigint);

-- name: GetOwnedCalendarByID :one
SELECT *
FROM calendars
WHERE id = @id::bigint
  AND owner_id = @owner_id::bigint;

-- name: GetCalendarByOwnerURI :one
SELECT *
FROM calendars
WHERE owner_id = @owner_id::bigint
  AND lower(uri_name) = lower(@uri_name::text);

-- name: GetDefaultCalendarByOwner :one
SELECT *
FROM calendars
WHERE owner_id = @owner_id::bigint
  AND is_default = true;

-- name: CreateCalendar :one
INSERT INTO calendars (id, owner_id, uri_name, name, description, color, timezone, transparent, is_default, dead_props)
VALUES (@id::bigint, @owner_id::bigint, @uri_name::text, @name::text, @description::text,
        @color::text, @timezone::text, @transparent::boolean, @is_default::boolean, @dead_props::jsonb)
RETURNING *;

-- name: UpdateCalendar :one
UPDATE calendars
SET name        = @name::text,
    description = @description::text,
    color       = @color::text,
    timezone    = @timezone::text,
    transparent = @transparent::boolean,
    dead_props  = @dead_props::jsonb,
    change_seq  = change_seq + 1,
    ctag        = (change_seq + 1)::text,
    updated_at  = now()
WHERE id = @id::bigint
  AND owner_id = @owner_id::bigint
RETURNING *;

-- name: UpdateCalendarDeadProps :one
UPDATE calendars
SET dead_props = @dead_props::jsonb,
    change_seq = change_seq + 1,
    ctag       = (change_seq + 1)::text,
    updated_at = now()
WHERE id = @id::bigint
  AND owner_id = @owner_id::bigint
RETURNING *;

-- name: DeleteCalendar :execrows
DELETE FROM calendars
WHERE id = @id::bigint
  AND owner_id = @owner_id::bigint;

-- name: BumpCalendarChange :one
UPDATE calendars
SET change_seq = change_seq + 1,
    ctag       = (change_seq + 1)::text,
    updated_at = now()
WHERE id = @id::bigint
RETURNING change_seq, ctag;

-- name: LockCalendar :one
SELECT id
FROM calendars
WHERE id = @id::bigint
FOR UPDATE;

-- name: ListCalendarObjectsForRange :many
SELECT *
FROM calendar_objects
WHERE calendar_id = ANY(@calendar_ids::bigint[])
  AND (
    recurring = true
    OR dtstart_utc IS NULL
    OR (
      dtstart_utc < @range_end::timestamptz
      AND COALESCE(dtend_utc, dtstart_utc + interval '1 second') > @range_start::timestamptz
    )
  )
ORDER BY dtstart_utc NULLS LAST, id;

-- name: ListCalendarObjects :many
SELECT *
FROM calendar_objects
WHERE calendar_id = @calendar_id::bigint
ORDER BY dtstart_utc NULLS LAST, id;

-- name: GetCalendarObjectByID :one
SELECT *
FROM calendar_objects
WHERE id = @id::bigint;

-- name: GetCalendarObjectByResource :one
SELECT *
FROM calendar_objects
WHERE calendar_id = @calendar_id::bigint
  AND resource_name = @resource_name::text;

-- name: GetCalendarObjectByUID :one
SELECT *
FROM calendar_objects
WHERE calendar_id = @calendar_id::bigint
  AND uid = @uid::text;

-- name: InsertCalendarObject :one
INSERT INTO calendar_objects (id, calendar_id, resource_name, uid, component_type, ical, etag, summary,
                              dtstart_utc, dtend_utc, all_day, recurring)
VALUES (@id::bigint, @calendar_id::bigint, @resource_name::text, @uid::text, @component_type::text,
        @ical::text, @etag::text, @summary::text, @dtstart_utc::timestamptz, @dtend_utc::timestamptz,
        @all_day::boolean, @recurring::boolean)
RETURNING *;

-- name: UpdateCalendarObject :one
UPDATE calendar_objects
SET resource_name = @resource_name::text,
    uid           = @uid::text,
    component_type = @component_type::text,
    ical          = @ical::text,
    etag          = @etag::text,
    summary       = @summary::text,
    dtstart_utc   = @dtstart_utc::timestamptz,
    dtend_utc     = @dtend_utc::timestamptz,
    all_day       = @all_day::boolean,
    recurring     = @recurring::boolean,
    updated_at    = now()
WHERE id = @id::bigint
RETURNING *;

-- name: DeleteCalendarObjectByID :execrows
DELETE FROM calendar_objects
WHERE id = @id::bigint;

-- name: InsertCalendarChange :exec
INSERT INTO calendar_changes (calendar_id, seq, resource_name, action)
VALUES (@calendar_id::bigint, @seq::bigint, @resource_name::text, @action::text);

-- name: ListCalendarChangesSince :many
SELECT seq, resource_name, action, changed_at
FROM calendar_changes
WHERE calendar_id = @calendar_id::bigint
  AND seq > @after_seq::bigint
ORDER BY seq ASC;

-- name: DeleteCalendarChangesBefore :exec
DELETE FROM calendar_changes
WHERE calendar_id = @calendar_id::bigint
  AND seq <= @before_seq::bigint;

-- name: ListCalendarMemberIDs :many
SELECT owner_id
FROM calendars
WHERE id = @calendar_id::bigint
UNION
SELECT grantee_user_id
FROM calendar_shares
WHERE calendar_id = @calendar_id::bigint;

-- name: ListCalendarShares :many
SELECT s.id,
       s.calendar_id,
       s.grantee_user_id,
       s.role,
       s.created_at,
       s.updated_at,
       u.name AS user_name,
       u.email AS user_email,
       u.avatar AS user_avatar
FROM calendar_shares s
JOIN users u ON u.id = s.grantee_user_id
WHERE s.calendar_id = @calendar_id::bigint
ORDER BY u.name ASC, u.email ASC;

-- name: GetCalendarShare :one
SELECT *
FROM calendar_shares
WHERE id = @id::bigint
  AND calendar_id = @calendar_id::bigint;

-- name: GetCalendarShareByGrantee :one
SELECT *
FROM calendar_shares
WHERE calendar_id = @calendar_id::bigint
  AND grantee_user_id = @grantee_user_id::bigint;

-- name: CreateCalendarShare :one
INSERT INTO calendar_shares (id, calendar_id, grantee_user_id, role)
VALUES (@id::bigint, @calendar_id::bigint, @grantee_user_id::bigint, @role::text)
RETURNING *;

-- name: UpdateCalendarShareRole :one
UPDATE calendar_shares
SET role       = @role::text,
    updated_at = now()
WHERE id = @id::bigint
  AND calendar_id = @calendar_id::bigint
RETURNING *;

-- name: DeleteCalendarShare :execrows
DELETE FROM calendar_shares
WHERE id = @id::bigint
  AND calendar_id = @calendar_id::bigint;

-- name: FindShareCandidates :many
SELECT u.id, u.name, u.email, u.avatar
FROM users u
WHERE u.disabled_at IS NULL
  AND u.id <> @requester_id::bigint
  AND NOT EXISTS (
    SELECT 1 FROM calendar_shares s
    WHERE s.calendar_id = @calendar_id::bigint
      AND s.grantee_user_id = u.id
  )
  AND (
    @query::text = ''
    OR lower(u.name) LIKE '%' || lower(@query::text) || '%'
    OR lower(u.email) LIKE '%' || lower(@query::text) || '%'
  )
ORDER BY u.name ASC, u.email ASC
LIMIT 12;

-- name: FindUserByEmailForShare :one
SELECT id, name, email, avatar
FROM users
WHERE lower(email) = lower(@email::text)
  AND disabled_at IS NULL;

-- name: UpsertCalendarPreference :one
INSERT INTO calendar_preferences (user_id, calendar_id, hidden, color_override, position, updated_at)
VALUES (@user_id::bigint, @calendar_id::bigint, @hidden::boolean, @color_override::text, @position::integer, now())
ON CONFLICT (user_id, calendar_id)
DO UPDATE SET hidden = EXCLUDED.hidden,
              color_override = EXCLUDED.color_override,
              position = EXCLUDED.position,
              updated_at = now()
RETURNING *;
