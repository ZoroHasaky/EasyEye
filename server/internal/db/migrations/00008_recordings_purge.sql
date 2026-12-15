-- 手动删除录像（docs/03 §6.5）

-- +goose Up
-- 已删除的摄像头为 1 时，它留下的录像都要删除：删除摄像头时选了同时删除录像，或者在系统页删除了已删除摄像头的录像。
-- 删除摄像头时正在写入的文件几秒后才录完，录完后在下一次清理中删除。
ALTER TABLE cameras ADD COLUMN purge_recordings INTEGER NOT NULL DEFAULT 0 CHECK (purge_recordings IN (0, 1));
