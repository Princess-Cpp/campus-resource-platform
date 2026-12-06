CREATE TABLE IF NOT EXISTS d_room_disables (
 id VARCHAR(64) COLLATE utf8mb4_bin PRIMARY KEY,
 room_id VARCHAR(64) COLLATE utf8mb4_bin NOT NULL,
 actor_id VARCHAR(64) NOT NULL,
 reason VARCHAR(500) NOT NULL,
 forced BOOLEAN NOT NULL,
 occurred_at DATETIME(6) NOT NULL,
 correlation_id VARCHAR(64) NOT NULL,
 INDEX d_room_disable_history (room_id,occurred_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
INSERT IGNORE INTO d_roles (id,name) VALUES
 ('room_admin','教室管理员'),('emergency_room_admin','紧急停用管理员');
INSERT IGNORE INTO d_permissions (id,name) VALUES
 ('room.disable','停用辖区教室'),('room.force_disable','紧急停用有预约的辖区教室');
INSERT IGNORE INTO d_role_permissions (role_id,permission_id) VALUES
 ('room_admin','room.disable'),('emergency_room_admin','room.disable'),('emergency_room_admin','room.force_disable');
