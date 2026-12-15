package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/Antala/rlp-backend/internal/record"
)

// Contents is every row the server holds, each list in upload order.
type Contents struct {
	Speakers []SpeakerContent
	// Tombstones are withdrawn speakers as export rows: no scopes and no spoken consent.
	Tombstones  []record.Speaker
	Recordings  []RecordingContent
	Validations []record.Validation
}

type SpeakerContent struct {
	Row                record.Speaker
	ConsentAudioStored bool
}

type RecordingContent struct {
	Row         record.Recording
	AudioStored bool
}

// Contents reads every row in one transaction, so the lists agree with each other.
func (store *Store) Contents(ctx context.Context) (Contents, error) {
	return inTransaction(ctx, store.database, func(transaction *sql.Tx) (Contents, error) {
		var contents Contents
		var err error
		if contents.Speakers, err = readSpeakers(ctx, transaction); err != nil {
			return Contents{}, err
		}
		if contents.Tombstones, err = readTombstones(ctx, transaction); err != nil {
			return Contents{}, err
		}
		if contents.Recordings, err = readRecordings(ctx, transaction); err != nil {
			return Contents{}, err
		}
		if contents.Validations, err = readValidations(ctx, transaction); err != nil {
			return Contents{}, err
		}
		return contents, nil
	})
}

func readSpeakers(ctx context.Context, transaction *sql.Tx) ([]SpeakerContent, error) {
	return readRows(ctx, transaction, "SELECT row, consent_audio_sha256 IS NOT NULL FROM speakers ORDER BY rowid", func(rows *sql.Rows) (SpeakerContent, error) {
		var content SpeakerContent
		var row []byte
		if err := rows.Scan(&row, &content.ConsentAudioStored); err != nil {
			return SpeakerContent{}, err
		}
		return content, json.Unmarshal(row, &content.Row)
	})
}

func readTombstones(ctx context.Context, transaction *sql.Tx) ([]record.Speaker, error) {
	return readRows(ctx, transaction, "SELECT speaker, variety, consented_on FROM tombstones WHERE variety IS NOT NULL ORDER BY rowid", func(rows *sql.Rows) (record.Speaker, error) {
		speaker := record.Speaker{Scopes: []string{}, Withdrawn: true}
		err := rows.Scan(&speaker.Speaker, &speaker.Variety, &speaker.ConsentedOn)
		return speaker, err
	})
}

func readRecordings(ctx context.Context, transaction *sql.Tx) ([]RecordingContent, error) {
	return readRows(ctx, transaction, "SELECT row, audio_sha256 IS NOT NULL FROM recordings ORDER BY rowid", func(rows *sql.Rows) (RecordingContent, error) {
		var content RecordingContent
		var row []byte
		if err := rows.Scan(&row, &content.AudioStored); err != nil {
			return RecordingContent{}, err
		}
		return content, json.Unmarshal(row, &content.Row)
	})
}

func readValidations(ctx context.Context, transaction *sql.Tx) ([]record.Validation, error) {
	return readRows(ctx, transaction, "SELECT row FROM validations ORDER BY position", func(rows *sql.Rows) (record.Validation, error) {
		var validation record.Validation
		var row []byte
		if err := rows.Scan(&row); err != nil {
			return record.Validation{}, err
		}
		return validation, json.Unmarshal(row, &validation)
	})
}

func readRows[T any](ctx context.Context, transaction *sql.Tx, query string, scan func(*sql.Rows) (T, error)) ([]T, error) {
	rows, err := transaction.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	values := []T{}
	for rows.Next() {
		value, err := scan(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

// RecordSnapshot adds a snapshot taken on the day of takenOn to the register, with the speakers it holds data from.
func (store *Store) RecordSnapshot(ctx context.Context, takenOn time.Time, speakers []string) error {
	_, err := inTransaction(ctx, store.database, func(transaction *sql.Tx) (struct{}, error) {
		var snapshot int64
		if err := transaction.QueryRowContext(ctx, "INSERT INTO snapshots (taken_on) VALUES (?) RETURNING id", day(takenOn)).Scan(&snapshot); err != nil {
			return struct{}{}, err
		}
		for _, speaker := range speakers {
			if _, err := transaction.ExecContext(ctx, "INSERT INTO snapshot_speakers (snapshot_id, speaker) VALUES (?, ?)", snapshot, speaker); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	})
	return err
}
