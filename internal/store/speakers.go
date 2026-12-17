package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Antala/rlp-backend/internal/record"
)

// PutSpeaker stores, replaces or withdraws a speaker owned by device.
func (store *Store) PutSpeaker(ctx context.Context, device DeviceID, speaker record.Speaker, today time.Time) (Result, error) {
	if speaker.Withdrawn {
		return inTransaction(ctx, store.database, func(transaction *sql.Tx) (Result, error) {
			return withdraw(ctx, transaction, device, speaker, today)
		})
	}
	return inTransaction(ctx, store.database, func(transaction *sql.Tx) (Result, error) {
		return putSpeaker(ctx, transaction, device, speaker)
	})
}

func putSpeaker(ctx context.Context, transaction *sql.Tx, device DeviceID, speaker record.Speaker) (Result, error) {
	if err := checkNotWithdrawn(ctx, transaction, device, speaker.Speaker); err != nil {
		return "", err
	}
	row, err := json.Marshal(speaker)
	if err != nil {
		return "", err
	}

	stored, owner, err := readSpeaker(ctx, transaction, speaker.Speaker)
	if errors.Is(err, sql.ErrNoRows) {
		_, err := transaction.ExecContext(ctx, "INSERT INTO speakers (speaker, device_id, row) VALUES (?, ?, ?)", speaker.Speaker, device, string(row))
		return Stored, err
	}
	if err != nil {
		return "", err
	}
	if owner != device {
		return "", ErrOwnedElsewhere
	}
	if err := record.CheckSpeakerChange(stored, speaker); err != nil {
		return "", err
	}
	if stored.Equal(speaker) {
		return Unchanged, nil
	}

	if stored.ConsentAudio != nil && speaker.ConsentAudio == nil {
		if err := queueBlobDeletion(ctx, transaction, *stored.ConsentAudio); err != nil {
			return "", err
		}
		if _, err := transaction.ExecContext(ctx, "UPDATE speakers SET consent_audio_sha256 = NULL WHERE speaker = ?", speaker.Speaker); err != nil {
			return "", err
		}
	}
	_, err = transaction.ExecContext(ctx, "UPDATE speakers SET row = ? WHERE speaker = ?", string(row), speaker.Speaker)
	return Stored, err
}

// withdraw deletes everything the speaker took part in and leaves a tombstone owned by the speaker's device.
func withdraw(ctx context.Context, transaction *sql.Tx, device DeviceID, withdrawal record.Speaker, today time.Time) (Result, error) {
	owner, found, err := tombstoneOwner(ctx, transaction, withdrawal.Speaker)
	if err != nil {
		return "", err
	}
	if found && owner.Valid && owner.V != device {
		return "", ErrOwnedElsewhere
	}
	if found {
		return Withdrawn, nil
	}

	tombstone := withdrawal
	stored, holder, err := readSpeaker(ctx, transaction, withdrawal.Speaker)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return "", err
	case holder != device:
		return "", ErrOwnedElsewhere
	default:
		tombstone = stored
	}

	if err := deleteSpeaker(ctx, transaction, withdrawal.Speaker); err != nil {
		return "", err
	}
	return Withdrawn, insertTombstone(ctx, transaction, sql.Null[DeviceID]{V: device, Valid: true}, tombstone, today)
}

// WithdrawSpeaker withdraws a speaker on a privacy officer's word, as of the audit's day, deleting what the server holds as a phone's withdrawal would, and records the audit entry with it.
// A speaker the server never held gets a tombstone with no device, so that every device is refused that id.
func (store *Store) WithdrawSpeaker(ctx context.Context, speaker string, audit Audit) error {
	_, err := inTransaction(ctx, store.database, func(transaction *sql.Tx) (struct{}, error) {
		if err := withdrawSpeaker(ctx, transaction, speaker, audit.Day); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, appendAudit(ctx, transaction, audit)
	})
	return err
}

// ReplayWithdrawal withdraws, as of today, a speaker whose withdrawal a database restored from backup does not hold, as WithdrawSpeaker would.
func (store *Store) ReplayWithdrawal(ctx context.Context, speaker string, today time.Time) error {
	_, err := inTransaction(ctx, store.database, func(transaction *sql.Tx) (struct{}, error) {
		return struct{}{}, withdrawSpeaker(ctx, transaction, speaker, today)
	})
	return err
}

func withdrawSpeaker(ctx context.Context, transaction *sql.Tx, speaker string, today time.Time) error {
	_, found, err := tombstoneOwner(ctx, transaction, speaker)
	if err != nil || found {
		return err
	}
	stored, owner, err := readSpeaker(ctx, transaction, speaker)
	if errors.Is(err, sql.ErrNoRows) {
		_, err := transaction.ExecContext(ctx, "INSERT INTO tombstones (speaker, withdrawn_on) VALUES (?, ?)", speaker, day(today))
		return err
	}
	if err != nil {
		return err
	}
	if err := deleteSpeaker(ctx, transaction, speaker); err != nil {
		return err
	}
	return insertTombstone(ctx, transaction, sql.Null[DeviceID]{V: owner, Valid: true}, stored, today)
}

func insertTombstone(ctx context.Context, transaction *sql.Tx, owner sql.Null[DeviceID], speaker record.Speaker, today time.Time) error {
	_, err := transaction.ExecContext(ctx,
		"INSERT INTO tombstones (speaker, device_id, variety, consented_on, consent_version, withdrawn_on) VALUES (?, ?, ?, ?, ?, ?)",
		speaker.Speaker, owner, speaker.Variety, speaker.ConsentedOn, speaker.ConsentVersion, day(today),
	)
	return err
}

// deleteSpeaker removes the speaker, their recordings and every validation of those recordings or by the speaker, and queues their audio for deletion.
func deleteSpeaker(ctx context.Context, transaction *sql.Tx, speaker string) error {
	statements := []string{
		"INSERT INTO blob_deletions (key, speaker) SELECT json_extract(row, '$.audio'), ?1 FROM recordings WHERE speaker = ?1 ON CONFLICT (key) DO UPDATE SET speaker = excluded.speaker",
		"INSERT INTO blob_deletions (key, speaker) VALUES ('consent/' || ?1 || '.wav', ?1) ON CONFLICT (key) DO UPDATE SET speaker = excluded.speaker",
		"DELETE FROM validations WHERE validator = ?1 OR recording IN (SELECT id FROM recordings WHERE speaker = ?1)",
		"DELETE FROM recordings WHERE speaker = ?1",
		"DELETE FROM speakers WHERE speaker = ?1",
	}
	for _, statement := range statements {
		if _, err := transaction.ExecContext(ctx, statement, speaker); err != nil {
			return err
		}
	}
	return nil
}

// checkNotWithdrawn refuses a speaker id that has a tombstone, naming another device's tombstone as owned elsewhere.
// A tombstone with no device refuses every device as withdrawn.
func checkNotWithdrawn(ctx context.Context, database querier, device DeviceID, speaker string) error {
	owner, found, err := tombstoneOwner(ctx, database, speaker)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	if owner.Valid && owner.V != device {
		return ErrOwnedElsewhere
	}
	return ErrSpeakerWithdrawn
}

func tombstoneOwner(ctx context.Context, database querier, speaker string) (sql.Null[DeviceID], bool, error) {
	var owner sql.Null[DeviceID]
	err := database.QueryRowContext(ctx, "SELECT device_id FROM tombstones WHERE speaker = ?", speaker).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return owner, false, nil
	}
	return owner, err == nil, err
}

// readSpeaker fails with sql.ErrNoRows for a speaker the server does not hold.
func readSpeaker(ctx context.Context, database querier, id string) (record.Speaker, DeviceID, error) {
	var owner DeviceID
	var row []byte
	if err := database.QueryRowContext(ctx, "SELECT device_id, row FROM speakers WHERE speaker = ?", id).Scan(&owner, &row); err != nil {
		return record.Speaker{}, owner, err
	}
	var speaker record.Speaker
	err := json.Unmarshal(row, &speaker)
	return speaker, owner, err
}
