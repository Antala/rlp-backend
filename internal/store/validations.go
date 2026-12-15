package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Antala/rlp-backend/internal/record"
)

// PutValidation stores or replaces a check, by a speaker owned by device, of a recording owned by device.
func (store *Store) PutValidation(ctx context.Context, device DeviceID, validation record.Validation) (Result, error) {
	return inTransaction(ctx, store.database, func(transaction *sql.Tx) (Result, error) {
		return putValidation(ctx, transaction, device, validation)
	})
}

func putValidation(ctx context.Context, transaction *sql.Tx, device DeviceID, validation record.Validation) (Result, error) {
	recording, owner, err := readRecording(ctx, transaction, validation.Recording)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrRecordingUnknown
	}
	if err != nil {
		return "", err
	}
	if owner != device {
		return "", ErrOwnedElsewhere
	}
	if err := checkSpeakerOwned(ctx, transaction, device, validation.Validator); err != nil {
		return "", err
	}
	recordingSpeaker, _, err := readSpeaker(ctx, transaction, recording.Speaker)
	if err != nil {
		return "", err
	}
	if err := record.CheckValidationConsent(validation, recordingSpeaker); err != nil {
		return "", err
	}
	row, err := json.Marshal(validation)
	if err != nil {
		return "", err
	}

	stored, err := readValidation(ctx, transaction, validation.Recording, validation.Validator)
	if errors.Is(err, sql.ErrNoRows) {
		_, err := transaction.ExecContext(ctx, "INSERT INTO validations (recording, validator, row) VALUES (?, ?, ?)", validation.Recording, validation.Validator, string(row))
		return Stored, err
	}
	if err != nil {
		return "", err
	}
	if stored.Equal(validation) {
		return Unchanged, nil
	}
	_, err = transaction.ExecContext(ctx, "UPDATE validations SET row = ? WHERE recording = ? AND validator = ?", string(row), validation.Recording, validation.Validator)
	return Stored, err
}

func readValidation(ctx context.Context, database querier, recording, validator string) (record.Validation, error) {
	var row []byte
	if err := database.QueryRowContext(ctx, "SELECT row FROM validations WHERE recording = ? AND validator = ?", recording, validator).Scan(&row); err != nil {
		return record.Validation{}, err
	}
	var validation record.Validation
	err := json.Unmarshal(row, &validation)
	return validation, err
}
