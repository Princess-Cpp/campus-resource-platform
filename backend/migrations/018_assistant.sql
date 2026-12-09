CREATE TABLE IF NOT EXISTS d_assistant_sessions (
 session_hash CHAR(64) PRIMARY KEY,
 revision BIGINT NOT NULL,
 state MEDIUMBLOB NOT NULL,
 expires_at DATETIME(6) NOT NULL,
 INDEX assistant_expiry (expires_at)
);
