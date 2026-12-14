-- 录像容量上限（docs/03 §6.4）

-- +goose Up
-- 每个摄像头的录像容量上限（字节），0 表示不限制。超过时从这个摄像头最旧的录像开始删除。
-- 已删除的摄像头按删除时的上限清理。所有摄像头合计的上限保存在 settings 的 storage.limit_bytes。
ALTER TABLE cameras ADD COLUMN recordings_limit_bytes INTEGER NOT NULL DEFAULT 0 CHECK (recordings_limit_bytes >= 0);
