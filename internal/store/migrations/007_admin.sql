-- roles is a comma-separated list. user_handle is the random WebAuthn user id.
CREATE TABLE admins (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL,
	roles TEXT NOT NULL,
	user_handle BLOB NOT NULL UNIQUE,
	created_on TEXT NOT NULL
) STRICT;

-- expires_at is in Unix seconds. An invite is deleted when it is accepted.
CREATE TABLE admin_invites (
	token_hash BLOB PRIMARY KEY,
	name TEXT NOT NULL,
	roles TEXT NOT NULL,
	expires_at INTEGER NOT NULL
) STRICT;

-- credential is the WebAuthn credential as JSON, as the admin package encodes it.
CREATE TABLE passkeys (
	credential_id BLOB PRIMARY KEY,
	admin_id INTEGER NOT NULL REFERENCES admins (id),
	credential TEXT NOT NULL,
	created_on TEXT NOT NULL
) STRICT;

CREATE INDEX passkeys_by_admin ON passkeys (admin_id);

-- expires_at is in Unix seconds, and moves on with each use.
CREATE TABLE admin_sessions (
	token_hash BLOB PRIMARY KEY,
	admin_id INTEGER NOT NULL REFERENCES admins (id),
	expires_at INTEGER NOT NULL
) STRICT;

-- An entry with no admin was made from the command line.
CREATE TABLE audit_log (
	id INTEGER PRIMARY KEY,
	on_day TEXT NOT NULL,
	admin_id INTEGER REFERENCES admins (id),
	action TEXT NOT NULL,
	target TEXT NOT NULL
) STRICT;

CREATE TRIGGER audit_log_no_update BEFORE UPDATE ON audit_log BEGIN SELECT RAISE(ABORT, 'the audit log is append-only'); END;
CREATE TRIGGER audit_log_no_delete BEFORE DELETE ON audit_log BEGIN SELECT RAISE(ABORT, 'the audit log is append-only'); END;

CREATE TABLE breaches (
	id INTEGER PRIMARY KEY,
	noticed_on TEXT NOT NULL,
	recorded_on TEXT NOT NULL,
	admin_id INTEGER NOT NULL REFERENCES admins (id),
	summary TEXT NOT NULL
) STRICT;

CREATE TRIGGER breaches_no_update BEFORE UPDATE ON breaches BEGIN SELECT RAISE(ABORT, 'the breach log is append-only'); END;
CREATE TRIGGER breaches_no_delete BEFORE DELETE ON breaches BEGIN SELECT RAISE(ABORT, 'the breach log is append-only'); END;

-- The withdrawn speaker a queued deletion belongs to, so the dashboard can show what is left to delete.
ALTER TABLE blob_deletions ADD COLUMN speaker TEXT;
