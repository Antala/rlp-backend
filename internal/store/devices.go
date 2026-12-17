package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// CreateDevice records an enrolled device, which owns what it uploads from then on.
func (store *Store) CreateDevice(ctx context.Context, label string, tokenHash []byte, today time.Time) (DeviceID, error) {
	return insertDevice(ctx, store.database, label, tokenHash, today)
}

func insertDevice(ctx context.Context, database querier, label string, tokenHash []byte, today time.Time) (DeviceID, error) {
	var device DeviceID
	err := database.QueryRowContext(ctx,
		"INSERT INTO devices (label, token_hash, created_on) VALUES (?, ?, ?) RETURNING id",
		label, tokenHash, day(today),
	).Scan(&device)
	return device, err
}

// CreateEnrolment records a code a phone can redeem once, before expiresAt, to become a device with this label, and records the audit entry with it.
func (store *Store) CreateEnrolment(ctx context.Context, label string, codeHash []byte, expiresAt time.Time, audit Audit) error {
	_, err := inTransaction(ctx, store.database, func(transaction *sql.Tx) (struct{}, error) {
		if _, err := transaction.ExecContext(ctx,
			"INSERT INTO enrolments (code_hash, label, expires_at) VALUES (?, ?, ?)",
			codeHash, label, expiresAt.Unix(),
		); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, appendAudit(ctx, transaction, audit)
	})
	return err
}

// CreateReenrolment records a code that, redeemed once before expiresAt, gives device a new token and keeps what it owns, and records the audit entry with it.
// It fails with ErrDeviceUnknown when there is no such device.
func (store *Store) CreateReenrolment(ctx context.Context, device DeviceID, codeHash []byte, expiresAt time.Time, audit Audit) error {
	_, err := inTransaction(ctx, store.database, func(transaction *sql.Tx) (struct{}, error) {
		result, err := transaction.ExecContext(ctx,
			"INSERT INTO enrolments (code_hash, label, expires_at, device_id) SELECT ?, label, ?, id FROM devices WHERE id = ?",
			codeHash, expiresAt.Unix(), device,
		)
		if err := expectOneRow(result, err, ErrDeviceUnknown); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, appendAudit(ctx, transaction, audit)
	})
	return err
}

// Redeem uses up an enrolment and creates its device, or replaces the token of the device it names, which tokenHash then authenticates.
// It fails with ErrUnauthorised for an unknown, used or expired code.
func (store *Store) Redeem(ctx context.Context, codeHash, tokenHash []byte, now time.Time) (DeviceID, error) {
	// Commit even when the code is refused, so that expired enrolments are deleted either way.
	device, err := inTransaction(ctx, store.database, func(transaction *sql.Tx) (DeviceID, error) {
		if err := deleteExpiredEnrolments(ctx, transaction, now); err != nil {
			return 0, err
		}
		var label string
		var existing sql.Null[DeviceID]
		err := transaction.QueryRowContext(ctx, "DELETE FROM enrolments WHERE code_hash = ? RETURNING label, device_id", codeHash).Scan(&label, &existing)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil
		}
		if err != nil {
			return 0, err
		}
		if existing.Valid {
			_, err := transaction.ExecContext(ctx, "UPDATE devices SET token_hash = ?, revoked_on = NULL WHERE id = ?", tokenHash, existing.V)
			return existing.V, err
		}
		return insertDevice(ctx, transaction, label, tokenHash, now)
	})
	if err == nil && device == 0 {
		return 0, ErrUnauthorised
	}
	return device, err
}

// Authenticate finds the device a token belongs to and records today as its last-seen day.
// It fails with ErrUnauthorised for an unknown token and ErrRevoked for a revoked device's token.
func (store *Store) Authenticate(ctx context.Context, tokenHash []byte, today time.Time) (DeviceID, error) {
	var device DeviceID
	var lastSeen, revoked sql.NullString
	err := store.database.QueryRowContext(ctx,
		"SELECT id, last_seen_on, revoked_on FROM devices WHERE token_hash = ?", tokenHash,
	).Scan(&device, &lastSeen, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrUnauthorised
	}
	if err != nil {
		return 0, err
	}
	if revoked.Valid {
		return 0, ErrRevoked
	}
	if lastSeen.String == day(today) {
		return device, nil
	}

	_, err = store.database.ExecContext(ctx, "UPDATE devices SET last_seen_on = ? WHERE id = ?", day(today), device)
	return device, err
}

// LeaveDevice stops the device's token from authenticating, at the device's own request. What the device uploaded stays.
// It fails with ErrDeviceUnknown when there is no such device.
func (store *Store) LeaveDevice(ctx context.Context, device DeviceID, today time.Time) error {
	return revokeDevice(ctx, store.database, device, today)
}

// RevokeDevice stops the device's token from authenticating from the audit's day, and records the audit entry with it. What the device uploaded stays.
// A device already revoked keeps its first day. It fails with ErrDeviceUnknown when there is no such device.
func (store *Store) RevokeDevice(ctx context.Context, device DeviceID, audit Audit) error {
	_, err := inTransaction(ctx, store.database, func(transaction *sql.Tx) (struct{}, error) {
		if err := revokeDevice(ctx, transaction, device, audit.Day); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, appendAudit(ctx, transaction, audit)
	})
	return err
}

func revokeDevice(ctx context.Context, database querier, device DeviceID, today time.Time) error {
	result, err := database.ExecContext(ctx, "UPDATE devices SET revoked_on = coalesce(revoked_on, ?) WHERE id = ?", day(today), device)
	return expectOneRow(result, err, ErrDeviceUnknown)
}

// DeleteExpiredEnrolments deletes the join codes that expired by now, so that no expiry time outlives its code for long.
func (store *Store) DeleteExpiredEnrolments(ctx context.Context, now time.Time) error {
	return deleteExpiredEnrolments(ctx, store.database, now)
}

func deleteExpiredEnrolments(ctx context.Context, database querier, now time.Time) error {
	_, err := database.ExecContext(ctx, "DELETE FROM enrolments WHERE expires_at <= ?", now.Unix())
	return err
}
