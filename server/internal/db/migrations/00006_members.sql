-- 家庭成员：按摄像头授权、邀请（docs/03 §10，docs/04 §4.4、§5）

-- +goose Up
-- 管理员不需要记录，拥有全部权限。摄像头软删除后记录保留，不影响什么：已删除的摄像头不出现在列表里。
CREATE TABLE user_camera_permissions (
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    camera_id    INTEGER NOT NULL REFERENCES cameras (id),
    can_live     INTEGER NOT NULL DEFAULT 0,
    can_playback INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (user_id, camera_id)
);

-- 邀请码只存 SHA-256 哈希，24 小时内有效，只能用一次。permissions 是 [{"cameraId":1,"live":true,"playback":false}]。
-- 创建邀请的管理员被删除后邀请一并删除；used_by 指向注册出来的成员，成员被删除后置空。
CREATE TABLE invites (
    id          INTEGER PRIMARY KEY,
    code_hash   BLOB    NOT NULL UNIQUE,
    created_by  INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    permissions TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(permissions)),
    expires_at  INTEGER NOT NULL,
    used_at     INTEGER,
    used_by     INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at  INTEGER NOT NULL
);
