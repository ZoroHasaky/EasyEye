-- 录像文件索引（docs/03 §4、§10）

-- +goose Up
-- path 相对录像目录，例如 cam_1_main/2026-12-11/10-00-00-123456_+0800.mp4。
-- status：recording（正在写入）、complete、damaged（无法解析）、deleting（清理中，M1-S8）。
-- start_ms 取自文件名（第一帧的接收时间），end_ms = start_ms + 视频时长；正在写入的文件定期更新 end_ms。
-- init_hash 是初始化段中轨道描述（stsd）的 SHA-256，编码参数变化时回放窗口在此断开（§5.1）。
-- cut_index 是回放切分点列表（recording.EncodeCuts），只有 complete 的文件才有。
-- 摄像头删除后录像保留，所以 camera_id 不级联删除。
CREATE TABLE recording_segments (
    id         INTEGER PRIMARY KEY,
    camera_id  INTEGER NOT NULL REFERENCES cameras (id),
    path       TEXT    NOT NULL UNIQUE,
    start_ms   INTEGER NOT NULL,
    end_ms     INTEGER NOT NULL,
    size_bytes INTEGER NOT NULL DEFAULT 0,
    status     TEXT    NOT NULL CHECK (status IN ('recording', 'complete', 'damaged', 'deleting')),
    init_hash  BLOB,
    cut_index  BLOB,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE INDEX recording_segments_camera_start ON recording_segments (camera_id, start_ms);
