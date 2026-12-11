-- 用户与会话（docs/03 §10，docs/04 §4）

-- +goose Up
CREATE TABLE users (
    id                  INTEGER PRIMARY KEY,
    -- 小写字母、数字和 . _ -，3～32 位，登录时不区分大小写（入库前转为小写）
    username            TEXT    NOT NULL UNIQUE,
    display_name        TEXT    NOT NULL,
    password_hash       TEXT    NOT NULL,
    role                TEXT    NOT NULL CHECK (role IN ('admin', 'member')),
    disabled            INTEGER NOT NULL DEFAULT 0,
    password_changed_at INTEGER NOT NULL,
    created_at          INTEGER NOT NULL,
    updated_at          INTEGER NOT NULL
);

-- 令牌只存 SHA-256 哈希。
-- Web：access_hash 是 Cookie 中的会话令牌，access_expires_at 与 expires_at 相同，访问时滑动续期。
-- Android：访问令牌 1 小时有效；刷新令牌每次使用后轮换，expires_at 随刷新滑动续期 90 天。
CREATE TABLE sessions (
    id                INTEGER PRIMARY KEY,
    user_id           INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    client_type       TEXT    NOT NULL CHECK (client_type IN ('web', 'android')),
    device_name       TEXT    NOT NULL,
    access_hash       BLOB    NOT NULL UNIQUE,
    access_expires_at INTEGER NOT NULL,
    refresh_hash      BLOB UNIQUE,
    prev_refresh_hash BLOB,
    rotated_at        INTEGER,
    remember          INTEGER NOT NULL DEFAULT 0,
    ip                TEXT    NOT NULL,
    last_seen_at      INTEGER NOT NULL,
    expires_at        INTEGER NOT NULL,
    created_at        INTEGER NOT NULL
);

CREATE INDEX sessions_user_id ON sessions (user_id);
CREATE INDEX sessions_prev_refresh_hash ON sessions (prev_refresh_hash);
