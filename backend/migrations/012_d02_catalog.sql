CREATE TABLE IF NOT EXISTS d_catalog_rooms (
 id VARCHAR(64) COLLATE utf8mb4_bin PRIMARY KEY,
 name VARCHAR(128) NOT NULL,
 area VARCHAR(128) NOT NULL,
 department VARCHAR(64) NOT NULL DEFAULT '',
 capacity INT NOT NULL CHECK (capacity > 0),
 status VARCHAR(16) COLLATE utf8mb4_bin NOT NULL CHECK (status IN ('ACTIVE','DISABLED','RETIRED')),
 open_hour INT NOT NULL,
 close_hour INT NOT NULL,
 CHECK (open_hour >= 0 AND close_hour <= 24 AND open_hour < close_hour)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS d_catalog_seats (
 id VARCHAR(64) COLLATE utf8mb4_bin PRIMARY KEY,
 room_id VARCHAR(64) COLLATE utf8mb4_bin NOT NULL,
 label VARCHAR(64) NOT NULL,
 outlet BOOLEAN NOT NULL,
 active BOOLEAN NOT NULL,
 UNIQUE KEY d_catalog_seat_label (room_id,label),
 FOREIGN KEY (room_id) REFERENCES d_catalog_rooms(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
