-- 房间与摄像头（docs/03 §3.1、§10）

-- +goose Up
CREATE TABLE rooms (
    id         INTEGER PRIMARY KEY,
    name       TEXT    NOT NULL UNIQUE,
    sort       INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

-- main_url、sub_url 不含账号密码；完整地址只在生成 MediaMTX 配置时拼出。
-- password_enc 用主密钥 AES-256-GCM 加密，附加数据为 "easyeye-camera-v1|<id>|password"。
-- 删除摄像头只设置 deleted_at，保留的录像在回放中归入“已删除的摄像头”。
CREATE TABLE cameras (
    id                 INTEGER PRIMARY KEY,
    name               TEXT    NOT NULL,
    room_id            INTEGER REFERENCES rooms (id) ON DELETE SET NULL,
    sort               INTEGER NOT NULL DEFAULT 0,
    enabled            INTEGER NOT NULL DEFAULT 1,
    main_url           TEXT    NOT NULL,
    sub_url            TEXT    NOT NULL DEFAULT '',
    username           TEXT    NOT NULL DEFAULT '',
    password_enc       BLOB,
    onvif_port         INTEGER,
    brand              TEXT    NOT NULL DEFAULT '',
    model              TEXT    NOT NULL DEFAULT '',
    record_enabled     INTEGER NOT NULL DEFAULT 1,
    record_audio       INTEGER NOT NULL DEFAULT 1,
    retention_days     INTEGER NOT NULL DEFAULT 7 CHECK (retention_days BETWEEN 1 AND 365),
    motion_enabled     INTEGER NOT NULL DEFAULT 1,
    motion_sensitivity INTEGER NOT NULL DEFAULT 5 CHECK (motion_sensitivity BETWEEN 1 AND 10),
    motion_masks       TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(motion_masks)),
    stream_info        TEXT    NOT NULL DEFAULT '{}' CHECK (json_valid(stream_info)),
    created_at         INTEGER NOT NULL,
    updated_at         INTEGER NOT NULL,
    deleted_at         INTEGER
);

CREATE INDEX cameras_room_id ON cameras (room_id);
