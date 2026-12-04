CREATE TABLE IF NOT EXISTS m2_maintenance_impacts (
 id VARCHAR(64) COLLATE utf8mb4_bin PRIMARY KEY,
 request_hash CHAR(64) NOT NULL,
 application_id VARCHAR(64) NOT NULL,
 payload JSON NOT NULL,
 state VARCHAR(16) NOT NULL DEFAULT 'PENDING',
 created_at DATETIME(6) NOT NULL,
 INDEX m2_impact_pending (state,application_id,id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
