-- A session's idle expiry is held in server memory, and an invitation expires by the day it was made, so neither stores a clock time.
ALTER TABLE admin_sessions DROP COLUMN expires_at;
ALTER TABLE admin_invites DROP COLUMN expires_at;
