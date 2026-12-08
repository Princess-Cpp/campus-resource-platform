CREATE TABLE IF NOT EXISTS d_room_enables (
 id VARCHAR(64) COLLATE utf8mb4_bin PRIMARY KEY,
 room_id VARCHAR(64) COLLATE utf8mb4_bin NOT NULL,
 actor_id VARCHAR(64) NOT NULL,
 reason VARCHAR(500) NOT NULL,
 occurred_at DATETIME(6) NOT NULL,
 correlation_id VARCHAR(64) NOT NULL,
 INDEX d_room_enable_history (room_id,occurred_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
INSERT IGNORE INTO d_permissions (id,name) VALUES
 ('room.enable','重新启用辖区已停用教室');
INSERT IGNORE INTO d_role_permissions (role_id,permission_id) VALUES
 ('room_admin','room.enable'),('emergency_room_admin','room.enable');
