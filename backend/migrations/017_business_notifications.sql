ALTER TABLE m1_outbox
 ADD COLUMN read_at DATETIME(6) NULL,
 ADD COLUMN lease_token VARCHAR(64) NOT NULL DEFAULT '',
 ADD COLUMN lease_until DATETIME(6) NULL,
 ADD INDEX m1_inbox (user_id,created_at,event_id),
 ADD INDEX m1_delivery (status,next_attempt,lease_until);
ALTER TABLE m2_outbox
 ADD COLUMN read_at DATETIME(6) NULL,
 ADD COLUMN delivered_at DATETIME(6) NULL,
 ADD COLUMN attempts INT NOT NULL DEFAULT 0,
 ADD COLUMN next_attempt DATETIME(6) NULL,
 ADD COLUMN lease_token VARCHAR(64) NOT NULL DEFAULT '',
 ADD COLUMN lease_until DATETIME(6) NULL,
 ADD INDEX m2_inbox (recipient_id,created_at,event_id),
 ADD INDEX m2_delivery (status,next_attempt,lease_until);
