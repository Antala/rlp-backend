-- When a passkey was last used on a session is a clock time, so only the server's memory holds it.
ALTER TABLE admin_sessions DROP COLUMN proved_at;
