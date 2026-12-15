package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Antala/rlp-backend/internal/record"
)

// PutRecording stores or replaces a recording of a speaker owned by device.
func (store *Store) PutRecording(ctx context.Context, device DeviceID, recording record.Recording) (Result, error) {
	return inTransaction(ctx, store.database, func(transaction *sql.Tx) (Result, error) {
		return putRecording(ctx, transaction, device, recording)
	})
}

func putRecording(ctx context.Context, transaction *sql.Tx, device DeviceID, recording record.Recording) (Result, error) {
	if err := checkSpeakerOwned(ctx, transaction, device, recording.Speaker); err != nil {
		return "", err
	}
	speaker, _, err := readSpeaker(ctx, transaction, recording.Speaker)
	if err != nil {
		return "", err
	}
	if err := record.CheckRecordingSpeaker(recording, speaker); err != nil {
		return "", err
	}
	row, err := json.Marshal(recording)
	if err != nil {
		return "", err
	}

	stored, owner, err := readRecording(ctx, transaction, recording.ID)
	if errors.Is(err, sql.ErrNoRows) {
		_, err := transaction.ExecContext(ctx, "INSERT INTO recordings (id, speaker, device_id, row) VALUES (?, ?, ?, ?)", recording.ID, recording.Speaker, device, string(row))
		return Stored, err
	}
	if err != nil {
		return "", err
	}
	if owner != device {
		return "", ErrOwnedElsewhere
	}
	if err := record.CheckRecordingChange(stored, recording); err != nil {
		return "", err
	}
	if stored.Equal(recording) {
		return Unchanged, nil
	}
	_, err = transaction.ExecContext(ctx, "UPDATE recordings SET row = ? WHERE id = ?", string(row), recording.ID)
	return Stored, err
}

// checkSpeakerOwned requires a speaker the server holds, not withdrawn and owned by device.
func checkSpeakerOwned(ctx context.Context, database querier, device DeviceID, speaker string) error {
	if err := checkNotWithdrawn(ctx, database, device, speaker); err != nil {
		return err
	}
	_, owner, err := readSpeaker(ctx, database, speaker)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrSpeakerUnknown
	}
	if err != nil {
		return err
	}
	if owner != device {
		return ErrOwnedElsewhere
	}
	return nil
}

// readRecording fails with sql.ErrNoRows for a recording the server does not hold.
func readRecording(ctx context.Context, database querier, id string) (record.Recording, DeviceID, error) {
	var owner DeviceID
	var row []byte
	if err := database.QueryRowContext(ctx, "SELECT device_id, row FROM recordings WHERE id = ?", id).Scan(&owner, &row); err != nil {
		return record.Recording{}, 0, err
	}
	var recording record.Recording
	err := json.Unmarshal(row, &recording)
	return recording, owner, err
}
