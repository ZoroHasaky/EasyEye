-- 移动片段（docs/03 §7.3、§10）

-- +goose Up
-- end_ms 为空表示片段还在进行中。服务启动时，上次没有结束的片段按 start_ms 结束（进程意外退出）。
-- peak_score 是片段内变化比例的最大值（0～1），时间轴按它显示深浅。
-- 摄像头删除后片段与录像一起保留，所以 camera_id 不级联删除。
CREATE TABLE motion_events (
    id         INTEGER PRIMARY KEY,
    camera_id  INTEGER NOT NULL REFERENCES cameras (id),
    start_ms   INTEGER NOT NULL,
    end_ms     INTEGER,
    peak_score REAL    NOT NULL DEFAULT 0
);

CREATE INDEX motion_events_camera_start ON motion_events (camera_id, start_ms);
