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
	if found && owner != device {
		return "", ErrOwnedElsewhere
	}
	if found {
		return Withdrawn, nil
	}

	tombstone := withdrawal
	stored, owner, err := readSpeaker(ctx, transaction, withdrawal.Speaker)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return "", err
	case owner != device:
		return "", ErrOwnedElsewhere
	default:
		tombstone = stored
	}

	if err := deleteSpeaker(ctx, transaction, withdrawal.Speaker); err != nil {
		return "", err
	}
	_, err = transaction.ExecContext(ctx,
		"INSERT INTO tombstones (speaker, device_id, variety, consented_on, withdrawn_on) VALUES (?, ?, ?, ?, ?)",
		tombstone.Speaker, device, tombstone.Variety, tombstone.ConsentedOn, day(today),
	)
	return Withdrawn, err
}

// deleteSpeaker removes the speaker, their recordings and every validation of those recordings or by the speaker, and queues their audio for deletion.
func deleteSpeaker(ctx context.Context, transaction *sql.Tx, speaker string) error {
	statements := []string{
		"INSERT OR IGNORE INTO blob_deletions (key) SELECT json_extract(row, '$.audio') FROM recordings WHERE speaker = ?1",
		"INSERT OR IGNORE INTO blob_deletions (key) VALUES ('consent/' || ?1 || '.wav')",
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
func checkNotWithdrawn(ctx context.Context, database querier, device DeviceID, speaker string) error {
	owner, found, err := tombstoneOwner(ctx, database, speaker)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	if owner != device {
		return ErrOwnedElsewhere
	}
	return ErrSpeakerWithdrawn
}

func tombstoneOwner(ctx context.Context, database querier, speaker string) (DeviceID, bool, error) {
	var owner DeviceID
	err := database.QueryRowContext(ctx, "SELECT device_id FROM tombstones WHERE speaker = ?", speaker).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return owner, err == nil, err
}

// readSpeaker fails with sql.ErrNoRows for a speaker the server does not hold.
func readSpeaker(ctx context.Context, database querier, id string) (record.Speaker, DeviceID, error) {
	var owner DeviceID
	var row []byte
	if err := database.QueryRowContext(ctx, "SELECT device_id, row FROM speakers WHERE speaker = ?", id).Scan(&owner, &row); err != nil {
		return record.Speaker{}, 0, err
	}
	var speaker record.Speaker
	err := json.Unmarshal(row, &speaker)
	return speaker, owner, err
}
