-- 迁移只向前执行，已发布的迁移文件不再修改（docs/07 §4.5），所以不写 Down。
-- 时间一律存 UTC 毫秒时间戳（docs/03 §9.1）。

-- +goose Up
-- 服务器名称、家庭时区、外网地址、存储阈值等设置（docs/03 §10）
CREATE TABLE settings (
    key        TEXT    NOT NULL PRIMARY KEY,
    value      TEXT    NOT NULL CHECK (json_valid(value)),
    updated_at INTEGER NOT NULL
);
