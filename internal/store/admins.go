package store

import (
	"context"
	"database/sql"
	"errors"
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

// CreateInvite records an invitation that, accepted once before expiresAt, creates an admin with these roles.
func (store *Store) CreateInvite(ctx context.Context, name string, roles []string, tokenHash []byte, expiresAt time.Time) error {
	_, err := store.database.ExecContext(ctx,
		"INSERT INTO admin_invites (token_hash, name, roles, expires_at) VALUES (?, ?, ?, ?)",
		tokenHash, name, strings.Join(roles, ","), expiresAt.Unix(),
	)
	return err
}

// Invite fails with ErrUnauthorised for an unknown, accepted or expired invitation.
func (store *Store) Invite(ctx context.Context, tokenHash []byte, now time.Time) (Invite, error) {
	var invite Invite
	var roles string
	err := store.database.QueryRowContext(ctx,
		"SELECT name, roles FROM admin_invites WHERE token_hash = ? AND expires_at > ?", tokenHash, now.Unix(),
	).Scan(&invite.Name, &roles)
	if errors.Is(err, sql.ErrNoRows) {
		return Invite{}, ErrUnauthorised
	}
	invite.Roles = strings.Split(roles, ",")
	return invite, err
}

// AcceptInvite uses up an invitation and creates its admin with one passkey.
// It fails with ErrUnauthorised for an unknown, accepted or expired invitation.
func (store *Store) AcceptInvite(ctx context.Context, tokenHash, userHandle, credentialID, credential []byte, now time.Time) (AdminID, error) {
	return inTransaction(ctx, store.database, func(transaction *sql.Tx) (AdminID, error) {
		var name, roles string
		err := transaction.QueryRowContext(ctx,
			"DELETE FROM admin_invites WHERE token_hash = ? AND expires_at > ? RETURNING name, roles", tokenHash, now.Unix(),
		).Scan(&name, &roles)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrUnauthorised
		}
		if err != nil {
			return 0, err
		}
		var admin AdminID
		if err := transaction.QueryRowContext(ctx,
			"INSERT INTO admins (name, roles, user_handle, created_on) VALUES (?, ?, ?, ?) RETURNING id", name, roles, userHandle, day(now),
		).Scan(&admin); err != nil {
			return 0, err
		}
		_, err = transaction.ExecContext(ctx,
			"INSERT INTO passkeys (credential_id, admin_id, credential, created_on) VALUES (?, ?, ?, ?)", credentialID, admin, string(credential), day(now),
		)
		return admin, err
	})
}

// AdminByUserHandle fails with ErrUnauthorised when no admin has the handle.
func (store *Store) AdminByUserHandle(ctx context.Context, userHandle []byte) (Admin, error) {
	return readAdmin(ctx, store.database, "user_handle", userHandle)
}

func readAdmin(ctx context.Context, database querier, column string, value any) (Admin, error) {
	var admin Admin
	var roles string
	err := database.QueryRowContext(ctx,
		"SELECT id, name, roles, user_handle FROM admins WHERE "+column+" = ?", value,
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
	_, err := store.database.ExecContext(ctx, "UPDATE passkeys SET credential = ? WHERE credential_id = ?", string(credential), credentialID)
	return err
}

// CreateSession records a signed-in session that lasts until expiresAt unless it is used before then.
func (store *Store) CreateSession(ctx context.Context, tokenHash []byte, admin AdminID, expiresAt time.Time) error {
	_, err := store.database.ExecContext(ctx,
		"INSERT INTO admin_sessions (token_hash, admin_id, expires_at) VALUES (?, ?, ?)", tokenHash, admin, expiresAt.Unix(),
	)
	return err
}

// Session finds the admin of a live session and extends it to idle from now.
// It fails with ErrUnauthorised for an unknown, ended or expired session.
func (store *Store) Session(ctx context.Context, tokenHash []byte, now time.Time, idle time.Duration) (Admin, error) {
	return inTransaction(ctx, store.database, func(transaction *sql.Tx) (Admin, error) {
		if _, err := transaction.ExecContext(ctx, "DELETE FROM admin_sessions WHERE expires_at <= ?", now.Unix()); err != nil {
			return Admin{}, err
		}
		var admin AdminID
		err := transaction.QueryRowContext(ctx,
			"UPDATE admin_sessions SET expires_at = ? WHERE token_hash = ? RETURNING admin_id", now.Add(idle).Unix(), tokenHash,
		).Scan(&admin)
		if errors.Is(err, sql.ErrNoRows) {
			return Admin{}, ErrUnauthorised
		}
		if err != nil {
			return Admin{}, err
		}
		return readAdmin(ctx, transaction, "id", admin)
	})
}

func (store *Store) DeleteSession(ctx context.Context, tokenHash []byte) error {
	_, err := store.database.ExecContext(ctx, "DELETE FROM admin_sessions WHERE token_hash = ?", tokenHash)
	return err
}
