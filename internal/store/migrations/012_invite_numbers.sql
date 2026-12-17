-- An invitation's number identifies it to revoke-invite, so a number once given is never given again.
-- expires_at is in Unix seconds. An invitation is deleted when it is accepted or revoked.
CREATE TABLE admin_invites_numbered (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	token_hash BLOB NOT NULL UNIQUE,
	name TEXT NOT NULL,
	roles TEXT NOT NULL,
	expires_at INTEGER NOT NULL,
	invited_on TEXT NOT NULL DEFAULT ''
) STRICT;
INSERT INTO admin_invites_numbered (token_hash, name, roles, expires_at, invited_on)
	SELECT token_hash, name, roles, expires_at, invited_on FROM admin_invites ORDER BY rowid;
DROP TABLE admin_invites;
ALTER TABLE admin_invites_numbered RENAME TO admin_invites;
