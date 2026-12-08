INSERT IGNORE INTO d_roles (id,name) VALUES
 ('maintenance_worker','维修人员'),
 ('maintenance_supervisor','物业主管'),
 ('maintenance_observer','维修运营');
INSERT IGNORE INTO d_permissions (id,name) VALUES
 ('room.display','展示辖区教室签到码'),
 ('booking.stats','查看辖区预约统计'),
 ('workorder.repair','接单与维修'),
 ('workorder.supervise','处置辖区超时升级'),
 ('workorder.stats','查看辖区维修统计'),
 ('workorder.escalation.read','查看辖区升级记录');
INSERT IGNORE INTO d_role_permissions (role_id,permission_id) VALUES
 ('room_admin','room.display'), ('emergency_room_admin','room.display'),
 ('operator','booking.stats'),
 ('maintenance_worker','workorder.repair'),
 ('maintenance_supervisor','workorder.supervise'),
 ('maintenance_observer','workorder.stats'),
 ('maintenance_observer','workorder.escalation.read');
