-- invited_on is the day the invitation was made. An admin who accepted before it was recorded has the day they accepted.
ALTER TABLE admin_invites ADD COLUMN invited_on TEXT NOT NULL DEFAULT '';
UPDATE admin_invites SET invited_on = date(expires_at - 86400, 'unixepoch');
ALTER TABLE admins ADD COLUMN invited_on TEXT NOT NULL DEFAULT '';
UPDATE admins SET invited_on = created_on;

-- A removed admin keeps their row, with no roles, passkeys or sessions, so the audit and breach logs still name them.
ALTER TABLE admins ADD COLUMN removed_on TEXT;
