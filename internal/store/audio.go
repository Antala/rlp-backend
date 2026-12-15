package store

import (
	"context"
	"database/sql"
	"errors"
)

var (
	ErrAudioExists    = errors.New("store: other audio is already stored")
	ErrNoConsentAudio = errors.New("store: the speaker row names no spoken consent")
)

// Audio is where a row's audio goes and what is stored there already.
type Audio struct {
	Key string
	// Digest is empty until audio is stored.
	Digest string
	// Seconds is the recording's duration_s, and zero for spoken consent.
	Seconds float64
}

// RecordingAudio finds the audio of a recording owned by device.
func (store *Store) RecordingAudio(ctx context.Context, device DeviceID, id string) (Audio, error) {
	return recordingAudio(ctx, store.database, device, id)
}

func recordingAudio(ctx context.Context, database querier, device DeviceID, id string) (Audio, error) {
	recording, owner, err := readRecording(ctx, database, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Audio{}, ErrRecordingUnknown
	}
	if err != nil {
		return Audio{}, err
	}
	if owner != device {
		return Audio{}, ErrOwnedElsewhere
	}
	var digest sql.NullString
	if err := database.QueryRowContext(ctx, "SELECT audio_sha256 FROM recordings WHERE id = ?", id).Scan(&digest); err != nil {
		return Audio{}, err
	}
	return Audio{Key: recording.Audio, Digest: digest.String, Seconds: recording.DurationSeconds}, nil
}

// ConsentAudio finds the spoken consent of a speaker owned by device, which the speaker row must name.
func (store *Store) ConsentAudio(ctx context.Context, device DeviceID, speaker string) (Audio, error) {
	return consentAudio(ctx, store.database, device, speaker)
}

func consentAudio(ctx context.Context, database querier, device DeviceID, id string) (Audio, error) {
	if err := checkSpeakerOwned(ctx, database, device, id); err != nil {
		return Audio{}, err
	}
	speaker, _, err := readSpeaker(ctx, database, id)
	if err != nil {
		return Audio{}, err
	}
	if speaker.ConsentAudio == nil {
		return Audio{}, ErrNoConsentAudio
	}
	var digest sql.NullString
	if err := database.QueryRowContext(ctx, "SELECT consent_audio_sha256 FROM speakers WHERE speaker = ?", id).Scan(&digest); err != nil {
		return Audio{}, err
	}
	return Audio{Key: *speaker.ConsentAudio, Digest: digest.String}, nil
}

// MarkRecordingAudio records that the recording's audio, with this digest, is in the blob store.
// It fails as RecordingAudio does if the row has gone or changed hands since.
func (store *Store) MarkRecordingAudio(ctx context.Context, device DeviceID, id, digest string) error {
	_, err := inTransaction(ctx, store.database, func(transaction *sql.Tx) (struct{}, error) {
		audio, err := recordingAudio(ctx, transaction, device, id)
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, markAudio(ctx, transaction, audio, digest, "UPDATE recordings SET audio_sha256 = ? WHERE id = ?", id)
	})
	return err
}

// MarkConsentAudio records that the speaker's spoken consent, with this digest, is in the blob store.
// It fails as ConsentAudio does if the row has gone, been withdrawn or stopped naming spoken consent since.
func (store *Store) MarkConsentAudio(ctx context.Context, device DeviceID, speaker, digest string) error {
	_, err := inTransaction(ctx, store.database, func(transaction *sql.Tx) (struct{}, error) {
		audio, err := consentAudio(ctx, transaction, device, speaker)
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, markAudio(ctx, transaction, audio, digest, "UPDATE speakers SET consent_audio_sha256 = ? WHERE speaker = ?", speaker)
	})
	return err
}

// markAudio sets the digest and takes the key off the deletion queue, so a deletion queued before the upload cannot remove it.
func markAudio(ctx context.Context, transaction *sql.Tx, audio Audio, digest, update, id string) error {
	if audio.Digest != "" && audio.Digest != digest {
		return ErrAudioExists
	}
	if _, err := transaction.ExecContext(ctx, update, digest, id); err != nil {
		return err
	}
	_, err := transaction.ExecContext(ctx, "DELETE FROM blob_deletions WHERE key = ?", audio.Key)
	return err
}
