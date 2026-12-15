-- A passkey is named by its admin, such as "work laptop". One made by accepting an invitation is the admin's first.
ALTER TABLE passkeys ADD COLUMN name TEXT NOT NULL DEFAULT 'first passkey';

-- proved_at is in Unix seconds: when a passkey was last used on the session. A session from before it was recorded must prove one again.
ALTER TABLE admin_sessions ADD COLUMN proved_at INTEGER NOT NULL DEFAULT 0;
