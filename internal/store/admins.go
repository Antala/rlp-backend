package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

type AdminID int64

// Admin is someone who signs in to the dashboard. Credentials are their passkeys, each as the admin package encoded it.
type Admin struct {
	ID          AdminID
	Name        string
	Roles       []string
	UserHandle  []byte
	Credentials [][]byte
}

type Invite struct {
	Name  string
	Roles []string
}

// An invitation is open from the day it is made until the end of the next day, UTC.
const openInvite = "invited_on >= date(?, '-1 day')"

// CreateInvite records an invitation, made on the audit's day, that, accepted once by the end of the next day, creates an admin with these roles, and records the audit entry with it.
func (store *Store) CreateInvite(ctx context.Context, name string, roles []string, tokenHash []byte, audit Audit) error {
	_, err := inTransaction(ctx, store.database, func(transaction *sql.Tx) (struct{}, error) {
		if _, err := transaction.ExecContext(ctx,
			"INSERT INTO admin_invites (token_hash, name, roles, invited_on) VALUES (?, ?, ?, ?)",
			tokenHash, name, strings.Join(roles, ","), day(audit.Day.UTC()),
		); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, appendAudit(ctx, transaction, audit)
	})
	return err
}

// Invite fails with ErrUnauthorised for an unknown, accepted or expired invitation.
func (store *Store) Invite(ctx context.Context, tokenHash []byte, now time.Time) (Invite, error) {
	var invite Invite
	var roles string
	err := store.database.QueryRowContext(ctx,
		"SELECT name, roles FROM admin_invites WHERE token_hash = ? AND "+openInvite, tokenHash, day(now.UTC()),
	).Scan(&invite.Name, &roles)
	if errors.Is(err, sql.ErrNoRows) {
		return Invite{}, ErrUnauthorised
	}
	invite.Roles = strings.Split(roles, ",")
	return invite, err
}

// AcceptInvite uses up an invitation and creates its admin with one passkey, recording audit's entry for the new admin with it.
// It fails with ErrUnauthorised for an unknown, accepted or expired invitation.
func (store *Store) AcceptInvite(ctx context.Context, tokenHash, userHandle, credentialID, credential []byte, now time.Time, audit func(AdminID) Audit) (AdminID, error) {
	return inTransaction(ctx, store.database, func(transaction *sql.Tx) (AdminID, error) {
		var name, roles, invitedOn string
		err := transaction.QueryRowContext(ctx,
			"DELETE FROM admin_invites WHERE token_hash = ? AND "+openInvite+" RETURNING name, roles, invited_on", tokenHash, day(now.UTC()),
		).Scan(&name, &roles, &invitedOn)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrUnauthorised
		}
		if err != nil {
			return 0, err
		}
		var admin AdminID
		if err := transaction.QueryRowContext(ctx,
			"INSERT INTO admins (name, roles, user_handle, created_on, invited_on) VALUES (?, ?, ?, ?, ?) RETURNING id", name, roles, userHandle, day(now), invitedOn,
		).Scan(&admin); err != nil {
			return 0, err
		}
		if _, err := transaction.ExecContext(ctx,
			"INSERT INTO passkeys (credential_id, admin_id, credential, created_on) VALUES (?, ?, ?, ?)", credentialID, admin, string(credential), day(now),
		); err != nil {
			return 0, err
		}
		return admin, appendAudit(ctx, transaction, audit(admin))
	})
}

// AdminByUserHandle fails with ErrUnauthorised when no admin has the handle, or its admin was removed.
func (store *Store) AdminByUserHandle(ctx context.Context, userHandle []byte) (Admin, error) {
	return readAdmin(ctx, store.database, "user_handle", userHandle)
}

func readAdmin(ctx context.Context, database querier, column string, value any) (Admin, error) {
	var admin Admin
	var roles string
	err := database.QueryRowContext(ctx,
		"SELECT id, name, roles, user_handle FROM admins WHERE "+column+" = ? AND removed_on IS NULL", value,
	).Scan(&admin.ID, &admin.Name, &roles, &admin.UserHandle)
	if errors.Is(err, sql.ErrNoRows) {
		return Admin{}, ErrUnauthorised
	}
	if err != nil {
		return Admin{}, err
	}
	admin.Roles = strings.Split(roles, ",")

	rows, err := database.QueryContext(ctx, "SELECT credential FROM passkeys WHERE admin_id = ? ORDER BY rowid", admin.ID)
	if err != nil {
		return Admin{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var credential string
		if err := rows.Scan(&credential); err != nil {
			return Admin{}, err
		}
		admin.Credentials = append(admin.Credentials, []byte(credential))
	}
	return admin, rows.Err()
}

// UpdatePasskey stores a passkey's credential again after a sign-in has changed its counter or flags.
func (store *Store) UpdatePasskey(ctx context.Context, credentialID, credential []byte) error {
	return updatePasskey(ctx, store.database, credentialID, credential)
}

func updatePasskey(ctx context.Context, database querier, credentialID, credential []byte) error {
	_, err := database.ExecContext(ctx, "UPDATE passkeys SET credential = ? WHERE credential_id = ?", string(credential), credentialID)
	return err
}

// Passkey is one of an admin's passkeys as the dashboard lists it. AddedOn is a YYYY-MM-DD day.
type Passkey struct {
	CredentialID []byte
	Name         string
	AddedOn      string
}

// Passkeys lists an admin's passkeys in the order they were added.
func (store *Store) Passkeys(ctx context.Context, admin AdminID) ([]Passkey, error) {
	rows, err := store.database.QueryContext(ctx, "SELECT credential_id, name, created_on FROM passkeys WHERE admin_id = ? ORDER BY rowid", admin)
	if err != nil {
		return nil, err
	}
	return scanAll(rows, func(rows *sql.Rows) (Passkey, error) {
		var passkey Passkey
		err := rows.Scan(&passkey.CredentialID, &passkey.Name, &passkey.AddedOn)
		return passkey, err
	})
}

// AddPasskey gives an admin another passkey, added on the audit's day, and records the audit entry with it.
// It fails with ErrUnauthorised for an unknown or removed admin.
func (store *Store) AddPasskey(ctx context.Context, admin AdminID, credentialID, credential []byte, name string, audit Audit) error {
	_, err := inTransaction(ctx, store.database, func(transaction *sql.Tx) (struct{}, error) {
		result, err := transaction.ExecContext(ctx,
			"INSERT INTO passkeys (credential_id, admin_id, credential, name, created_on) SELECT ?, id, ?, ?, ? FROM admins WHERE id = ? AND removed_on IS NULL",
			credentialID, string(credential), name, day(audit.Day), admin,
		)
		if err != nil {
			return struct{}{}, err
		}
		added, err := result.RowsAffected()
		if err != nil {
			return struct{}{}, err
		}
		if added == 0 {
			return struct{}{}, ErrUnauthorised
		}
		return struct{}{}, appendAudit(ctx, transaction, audit)
	})
	return err
}

// RemovePasskey deletes one of an admin's passkeys and records the audit entry with it.
// It fails with ErrPasskeyUnknown for a passkey that is not theirs, and with ErrLastPasskey for the only one they have.
func (store *Store) RemovePasskey(ctx context.Context, admin AdminID, credentialID []byte, audit Audit) error {
	_, err := inTransaction(ctx, store.database, func(transaction *sql.Tx) (struct{}, error) {
		var held, total int
		err := transaction.QueryRowContext(ctx,
			"SELECT count(*) FILTER (WHERE credential_id = ?), count(*) FROM passkeys WHERE admin_id = ?",
			credentialID, admin,
		).Scan(&held, &total)
		if err != nil {
			return struct{}{}, err
		}
		if held == 0 {
			return struct{}{}, ErrPasskeyUnknown
		}
		if total == 1 {
			return struct{}{}, ErrLastPasskey
		}

		if _, err := transaction.ExecContext(ctx, "DELETE FROM passkeys WHERE credential_id = ? AND admin_id = ?", credentialID, admin); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, appendAudit(ctx, transaction, audit)
	})
	return err
}

// SignIn stores a passkey's credential again after a sign-in has changed its counter or flags, records a session for admin, and records the audit entry with them.
func (store *Store) SignIn(ctx context.Context, credentialID, credential, tokenHash []byte, admin AdminID, audit Audit) error {
	_, err := inTransaction(ctx, store.database, func(transaction *sql.Tx) (struct{}, error) {
		if err := updatePasskey(ctx, transaction, credentialID, credential); err != nil {
			return struct{}{}, err
		}
		if err := createSession(ctx, transaction, tokenHash, admin); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, appendAudit(ctx, transaction, audit)
	})
	return err
}

// CreateSession records a session, which lasts until it is deleted.
func (store *Store) CreateSession(ctx context.Context, tokenHash []byte, admin AdminID) error {
	return createSession(ctx, store.database, tokenHash, admin)
}

func createSession(ctx context.Context, database querier, tokenHash []byte, admin AdminID) error {
	_, err := database.ExecContext(ctx, "INSERT INTO admin_sessions (token_hash, admin_id) VALUES (?, ?)", tokenHash, admin)
	return err
}

// Session finds the admin of a session. It fails with ErrUnauthorised for an unknown or ended session.
func (store *Store) Session(ctx context.Context, tokenHash []byte) (Admin, error) {
	return inTransaction(ctx, store.database, func(transaction *sql.Tx) (Admin, error) {
		var admin AdminID
		err := transaction.QueryRowContext(ctx, "SELECT admin_id FROM admin_sessions WHERE token_hash = ?", tokenHash).Scan(&admin)
		if errors.Is(err, sql.ErrNoRows) {
			return Admin{}, ErrUnauthorised
		}
		if err != nil {
			return Admin{}, err
		}
		return readAdmin(ctx, transaction, "id", admin)
	})
}

// DeleteSessions ends every session.
func (store *Store) DeleteSessions(ctx context.Context) error {
	_, err := store.database.ExecContext(ctx, "DELETE FROM admin_sessions")
	return err
}

func (store *Store) DeleteSession(ctx context.Context, tokenHash []byte) error {
	return deleteSession(ctx, store.database, tokenHash)
}

func deleteSession(ctx context.Context, database querier, tokenHash []byte) error {
	_, err := database.ExecContext(ctx, "DELETE FROM admin_sessions WHERE token_hash = ?", tokenHash)
	return err
}

// SignOut ends a session and records the audit entry with it.
func (store *Store) SignOut(ctx context.Context, tokenHash []byte, audit Audit) error {
	_, err := inTransaction(ctx, store.database, func(transaction *sql.Tx) (struct{}, error) {
		if err := deleteSession(ctx, transaction, tokenHash); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, appendAudit(ctx, transaction, audit)
	})
	return err
}

var (
	ErrAdminUnknown   = errors.New("store: no such admin")
	ErrLastHolder     = errors.New("store: no other admin holds the role")
	ErrInviteUnknown  = errors.New("store: no such open invitation")
	ErrPasskeyUnknown = errors.New("store: the admin has no such passkey")
	ErrLastPasskey    = errors.New("store: the admin has no other passkey")
)

// AdminSummary is an admin as the command line lists them. InvitedOn is a YYYY-MM-DD day.
type AdminSummary struct {
	ID        AdminID
	Name      string
	Roles     []string
	InvitedOn string
}

// Admins lists every admin who has not been removed, in the order they joined.
func (store *Store) Admins(ctx context.Context) ([]AdminSummary, error) {
	rows, err := store.database.QueryContext(ctx, "SELECT id, name, roles, invited_on FROM admins WHERE removed_on IS NULL ORDER BY id")
	if err != nil {
		return nil, err
	}
	return scanAll(rows, func(rows *sql.Rows) (AdminSummary, error) {
		var admin AdminSummary
		var roles string
		err := rows.Scan(&admin.ID, &admin.Name, &roles, &admin.InvitedOn)
		admin.Roles = strings.Split(roles, ",")
		return admin, err
	})
}

// RemoveAdmin deletes an admin's passkeys and sessions and takes away their roles, keeping their name for the audit and breach logs, and records the audit entry with it.
// It fails with ErrAdminUnknown for an unknown or removed admin, and, unless allowLast, with ErrLastHolder when no other admin holds one of their roles.
func (store *Store) RemoveAdmin(ctx context.Context, admin AdminID, allowLast bool, audit Audit) error {
	_, err := inTransaction(ctx, store.database, func(transaction *sql.Tx) (struct{}, error) {
		roles, err := currentRoles(ctx, transaction, admin)
		if err != nil {
			return struct{}{}, err
		}
		if err := refuseLastHolder(ctx, transaction, admin, roles, allowLast); err != nil {
			return struct{}{}, err
		}
		if _, err := transaction.ExecContext(ctx, "UPDATE admins SET roles = '', removed_on = ? WHERE id = ?", day(audit.Day), admin); err != nil {
			return struct{}{}, err
		}
		if _, err := transaction.ExecContext(ctx, "DELETE FROM passkeys WHERE admin_id = ?", admin); err != nil {
			return struct{}{}, err
		}
		if _, err := transaction.ExecContext(ctx, "DELETE FROM admin_sessions WHERE admin_id = ?", admin); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, appendAudit(ctx, transaction, audit)
	})
	return err
}

// SetAdminRoles replaces an admin's roles and ends their sessions, so they next sign in with the new roles, and records the audit entry with it.
// It fails with ErrAdminUnknown for an unknown or removed admin, and, unless allowLast, with ErrLastHolder when it takes away a role no other admin holds.
func (store *Store) SetAdminRoles(ctx context.Context, admin AdminID, roles []string, allowLast bool, audit Audit) error {
	_, err := inTransaction(ctx, store.database, func(transaction *sql.Tx) (struct{}, error) {
		current, err := currentRoles(ctx, transaction, admin)
		if err != nil {
			return struct{}{}, err
		}
		taken := slices.DeleteFunc(current, func(role string) bool { return slices.Contains(roles, role) })
		if err := refuseLastHolder(ctx, transaction, admin, taken, allowLast); err != nil {
			return struct{}{}, err
		}
		if _, err := transaction.ExecContext(ctx, "UPDATE admins SET roles = ? WHERE id = ?", strings.Join(roles, ","), admin); err != nil {
			return struct{}{}, err
		}
		if _, err := transaction.ExecContext(ctx, "DELETE FROM admin_sessions WHERE admin_id = ?", admin); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, appendAudit(ctx, transaction, audit)
	})
	return err
}

// currentRoles fails with ErrAdminUnknown for an unknown or removed admin.
func currentRoles(ctx context.Context, transaction *sql.Tx, admin AdminID) ([]string, error) {
	var roles string
	err := transaction.QueryRowContext(ctx, "SELECT roles FROM admins WHERE id = ? AND removed_on IS NULL", admin).Scan(&roles)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAdminUnknown
	}
	return strings.Split(roles, ","), err
}

// refuseLastHolder fails with ErrLastHolder, naming the role, when no admin but this one holds one of the roles being taken from them.
func refuseLastHolder(ctx context.Context, transaction *sql.Tx, admin AdminID, taken []string, allowLast bool) error {
	if allowLast {
		return nil
	}
	rows, err := transaction.QueryContext(ctx, "SELECT roles FROM admins WHERE id != ? AND removed_on IS NULL", admin)
	if err != nil {
		return err
	}
	others, err := scanAll(rows, func(rows *sql.Rows) (string, error) {
		var roles string
		err := rows.Scan(&roles)
		return roles, err
	})
	if err != nil {
		return err
	}
	held := map[string]bool{}
	for _, roles := range others {
		for role := range strings.SplitSeq(roles, ",") {
			held[role] = true
		}
	}
	for _, role := range taken {
		if !held[role] {
			return fmt.Errorf("%w: %s", ErrLastHolder, role)
		}
	}
	return nil
}

type InviteID int64

// InviteSummary is an open invitation as the command line lists it. InvitedOn is a YYYY-MM-DD day.
type InviteSummary struct {
	ID        InviteID
	Name      string
	Roles     []string
	InvitedOn string
}

// OpenInvites lists the invitations neither accepted nor expired, in the order they were made.
func (store *Store) OpenInvites(ctx context.Context, now time.Time) ([]InviteSummary, error) {
	rows, err := store.database.QueryContext(ctx, "SELECT id, name, roles, invited_on FROM admin_invites WHERE "+openInvite+" ORDER BY id", day(now.UTC()))
	if err != nil {
		return nil, err
	}
	return scanAll(rows, func(rows *sql.Rows) (InviteSummary, error) {
		var invite InviteSummary
		var roles string
		err := rows.Scan(&invite.ID, &invite.Name, &roles, &invite.InvitedOn)
		invite.Roles = strings.Split(roles, ",")
		return invite, err
	})
}

// RevokeInvite deletes an open invitation, so its URL is refused, records audit's entry for the invitee with it, and returns the invitee's name.
// It fails with ErrInviteUnknown for an unknown, accepted or expired invitation.
func (store *Store) RevokeInvite(ctx context.Context, invite InviteID, now time.Time, audit func(name string) Audit) (string, error) {
	return inTransaction(ctx, store.database, func(transaction *sql.Tx) (string, error) {
		var name string
		err := transaction.QueryRowContext(ctx,
			"DELETE FROM admin_invites WHERE id = ? AND "+openInvite+" RETURNING name", invite, day(now.UTC()),
		).Scan(&name)
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrInviteUnknown
		}
		if err != nil {
			return "", err
		}
		return name, appendAudit(ctx, transaction, audit(name))
	})
}
