-- +goose Up
CREATE TABLE calendars
(
    id           BIGINT PRIMARY KEY,
    owner_id     BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    uri_name     TEXT NOT NULL,
    name         TEXT NOT NULL,
    description  TEXT NOT NULL DEFAULT '',
    color        TEXT NOT NULL DEFAULT '#c43e0c',
    timezone     TEXT NOT NULL DEFAULT 'UTC',
    transparent  BOOLEAN NOT NULL DEFAULT FALSE,
    is_default   BOOLEAN NOT NULL DEFAULT FALSE,
    change_seq   BIGINT NOT NULL DEFAULT 0,
    ctag         TEXT NOT NULL DEFAULT '1',
    dead_props   JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (owner_id, uri_name)
);

CREATE UNIQUE INDEX calendars_default_owner_idx ON calendars (owner_id) WHERE is_default;
CREATE INDEX calendars_owner_idx ON calendars (owner_id, created_at, id);
CREATE INDEX calendars_uri_idx ON calendars (owner_id, lower(uri_name));

CREATE TABLE calendar_objects
(
    id             BIGINT PRIMARY KEY,
    calendar_id    BIGINT NOT NULL REFERENCES calendars (id) ON DELETE CASCADE,
    resource_name  TEXT NOT NULL,
    uid            TEXT NOT NULL,
    component_type TEXT NOT NULL DEFAULT 'VEVENT',
    ical           TEXT NOT NULL,
    etag           TEXT NOT NULL,
    summary        TEXT NOT NULL DEFAULT '',
    dtstart_utc    TIMESTAMPTZ,
    dtend_utc      TIMESTAMPTZ,
    all_day        BOOLEAN NOT NULL DEFAULT FALSE,
    recurring      BOOLEAN NOT NULL DEFAULT FALSE,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (calendar_id, resource_name),
    UNIQUE (calendar_id, uid)
);

CREATE INDEX calendar_objects_calendar_idx ON calendar_objects (calendar_id, dtstart_utc, dtend_utc);
CREATE INDEX calendar_objects_uid_idx ON calendar_objects (uid);

CREATE TABLE calendar_shares
(
    id              BIGINT PRIMARY KEY,
    calendar_id     BIGINT NOT NULL REFERENCES calendars (id) ON DELETE CASCADE,
    grantee_user_id BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role            TEXT NOT NULL CHECK (role IN ('viewer', 'editor')),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (calendar_id, grantee_user_id)
);

CREATE INDEX calendar_shares_grantee_idx ON calendar_shares (grantee_user_id);

CREATE TABLE calendar_preferences
(
    user_id        BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    calendar_id    BIGINT NOT NULL REFERENCES calendars (id) ON DELETE CASCADE,
    hidden         BOOLEAN NOT NULL DEFAULT FALSE,
    color_override TEXT NOT NULL DEFAULT '',
    position       INTEGER NOT NULL DEFAULT 0,
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, calendar_id)
);

CREATE TABLE calendar_changes
(
    calendar_id   BIGINT NOT NULL REFERENCES calendars (id) ON DELETE CASCADE,
    seq           BIGINT NOT NULL,
    resource_name TEXT NOT NULL,
    action        TEXT NOT NULL CHECK (action IN ('add', 'update', 'delete')),
    changed_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (calendar_id, seq)
);

CREATE INDEX calendar_changes_time_idx ON calendar_changes (calendar_id, changed_at);

UPDATE instance_settings
SET settings = jsonb_set(settings, '{calendar}', '{"enabled": true}'::jsonb, true)
WHERE NOT (settings ? 'calendar');

-- +goose Down
DROP TABLE calendar_changes;
DROP TABLE calendar_preferences;
DROP TABLE calendar_shares;
DROP TABLE calendar_objects;
DROP TABLE calendars;
