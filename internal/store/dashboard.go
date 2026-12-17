package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

var ErrSnapshotUnknown = errors.New("store: no such snapshot")

// Tally counts the recordings that share a key, and their seconds.
type Tally struct {
	Key        string
	Recordings int
	Seconds    float64
}

// Overview is what the server holds, in aggregate only.
type Overview struct {
	Speakers    int
	Withdrawn   int
	Recordings  int
	AudioStored int
	Seconds     float64

	ByTextStatus []Tally
	ByVariety    []Tally
	// ByScope counts a recording once under each scope its speaker allows.
	ByScope []Tally
	// Checks counts checked recordings by verdict.
	Checks    []Tally
	Corrected int
}

const durationSeconds = "json_extract(recordings.row, '$.duration_s')"

// Overview reads every aggregate in one transaction, so they agree with each other.
func (store *Store) Overview(ctx context.Context) (Overview, error) {
	return inTransaction(ctx, store.database, func(transaction *sql.Tx) (Overview, error) {
		var overview Overview
		err := transaction.QueryRowContext(ctx, `
			SELECT
				(SELECT count(*) FROM speakers),
				(SELECT count(*) FROM tombstones),
				count(*), count(audio_sha256), coalesce(sum(`+durationSeconds+`), 0),
				(SELECT count(*) FROM validations WHERE json_extract(row, '$.corrected_text') IS NOT NULL)
			FROM recordings`,
		).Scan(&overview.Speakers, &overview.Withdrawn, &overview.Recordings, &overview.AudioStored, &overview.Seconds, &overview.Corrected)
		if err != nil {
			return Overview{}, err
		}

		tallies := []struct {
			into  *[]Tally
			query string
		}{
			{&overview.ByTextStatus, `
				SELECT json_extract(row, '$.text_status') AS key, count(*), sum(` + durationSeconds + `)
				FROM recordings GROUP BY key ORDER BY key`},
			{&overview.ByVariety, `
				SELECT json_extract(speakers.row, '$.variety') AS key, count(*), sum(` + durationSeconds + `)
				FROM recordings JOIN speakers USING (speaker) GROUP BY key ORDER BY key`},
			{&overview.ByScope, `
				SELECT scope.value, count(*), sum(` + durationSeconds + `)
				FROM recordings JOIN speakers USING (speaker), json_each(speakers.row, '$.scopes') AS scope
				GROUP BY scope.value ORDER BY scope.value`},
			{&overview.Checks, `
				SELECT json_extract(row, '$.verdict') AS key, count(*), 0.0
				FROM validations GROUP BY key ORDER BY key`},
		}
		for _, tally := range tallies {
			if *tally.into, err = readRows(ctx, transaction, tally.query, scanTally); err != nil {
				return Overview{}, err
			}
		}
		return overview, nil
	})
}

func scanTally(rows *sql.Rows) (Tally, error) {
	var tally Tally
	err := rows.Scan(&tally.Key, &tally.Recordings, &tally.Seconds)
	return tally, err
}

// Device is an enrolled device and how much it has uploaded. A day it has not reached is empty.
type Device struct {
	ID         DeviceID
	Label      string
	CreatedOn  string
	LastSeenOn string
	RevokedOn  string
	Speakers   int
	Recordings int
}

// Devices lists every device in the order it enrolled.
func (store *Store) Devices(ctx context.Context) ([]Device, error) {
	rows, err := store.database.QueryContext(ctx, `
		SELECT id, label, created_on, coalesce(last_seen_on, ''), coalesce(revoked_on, ''),
			(SELECT count(*) FROM speakers WHERE device_id = devices.id),
			(SELECT count(*) FROM recordings WHERE device_id = devices.id)
		FROM devices ORDER BY id`)
	if err != nil {
		return nil, err
	}
	return scanAll(rows, func(rows *sql.Rows) (Device, error) {
		var device Device
		err := rows.Scan(&device.ID, &device.Label, &device.CreatedOn, &device.LastSeenOn, &device.RevokedOn, &device.Speakers, &device.Recordings)
		return device, err
	})
}

// RelabelDevice renames a device and records the audit entry with it. It fails with ErrDeviceUnknown when there is no such device.
func (store *Store) RelabelDevice(ctx context.Context, device DeviceID, label string, audit Audit) error {
	_, err := inTransaction(ctx, store.database, func(transaction *sql.Tx) (struct{}, error) {
		result, err := transaction.ExecContext(ctx, "UPDATE devices SET label = ? WHERE id = ?", label, device)
		if err := expectOneRow(result, err, ErrDeviceUnknown); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, appendAudit(ctx, transaction, audit)
	})
	return err
}

// Withdrawal is how far a withdrawal has gone: the server's own copies, the snapshots holding the speaker, and the backups.
type Withdrawal struct {
	Speaker     string
	WithdrawnOn string
	// BlobsPending counts the speaker's audio files still to delete from the blob store.
	BlobsPending       int
	Snapshots          int
	SnapshotsDestroyed int
	// SnapshotsHolding numbers the snapshots holding the speaker that are not yet destroyed, in order.
	SnapshotsHolding []int64
	// BackupsAgeOutOn is the day the last backup holding the speaker is deleted, 30 days after the withdrawal.
	BackupsAgeOutOn string
}

// Withdrawals lists every withdrawal, newest first.
func (store *Store) Withdrawals(ctx context.Context) ([]Withdrawal, error) {
	rows, err := store.database.QueryContext(ctx, `
		SELECT speaker, withdrawn_on,
			(SELECT count(*) FROM blob_deletions WHERE blob_deletions.speaker = tombstones.speaker),
			(SELECT count(*) FROM snapshot_speakers WHERE snapshot_speakers.speaker = tombstones.speaker),
			(SELECT count(*) FROM snapshot_speakers JOIN snapshots ON snapshots.id = snapshot_speakers.snapshot_id
				WHERE snapshot_speakers.speaker = tombstones.speaker AND snapshots.destroyed_on IS NOT NULL),
			(SELECT json_group_array(snapshots.id ORDER BY snapshots.id) FROM snapshot_speakers JOIN snapshots ON snapshots.id = snapshot_speakers.snapshot_id
				WHERE snapshot_speakers.speaker = tombstones.speaker AND snapshots.destroyed_on IS NULL),
			date(withdrawn_on, '+30 days')
		FROM tombstones ORDER BY withdrawn_on DESC, rowid DESC`)
	if err != nil {
		return nil, err
	}
	return scanAll(rows, func(rows *sql.Rows) (Withdrawal, error) {
		var withdrawal Withdrawal
		var holding []byte
		if err := rows.Scan(&withdrawal.Speaker, &withdrawal.WithdrawnOn, &withdrawal.BlobsPending, &withdrawal.Snapshots, &withdrawal.SnapshotsDestroyed, &holding, &withdrawal.BackupsAgeOutOn); err != nil {
			return Withdrawal{}, err
		}
		return withdrawal, json.Unmarshal(holding, &withdrawal.SnapshotsHolding)
	})
}

// Snapshot is an entry in the register. DestroyedOn is empty until the data steward marks it destroyed.
type Snapshot struct {
	ID          int64
	TakenOn     string
	DestroyedOn string
	Speakers    int
}

// Snapshots lists the register, newest first.
func (store *Store) Snapshots(ctx context.Context) ([]Snapshot, error) {
	rows, err := store.database.QueryContext(ctx, `
		SELECT id, taken_on, coalesce(destroyed_on, ''), (SELECT count(*) FROM snapshot_speakers WHERE snapshot_id = snapshots.id)
		FROM snapshots ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	return scanAll(rows, func(rows *sql.Rows) (Snapshot, error) {
		var snapshot Snapshot
		err := rows.Scan(&snapshot.ID, &snapshot.TakenOn, &snapshot.DestroyedOn, &snapshot.Speakers)
		return snapshot, err
	})
}

// MarkSnapshotDestroyed records the audit's day as the day a snapshot was destroyed, and the audit entry with it. A snapshot already marked keeps its first day.
func (store *Store) MarkSnapshotDestroyed(ctx context.Context, id int64, audit Audit) error {
	_, err := inTransaction(ctx, store.database, func(transaction *sql.Tx) (struct{}, error) {
		result, err := transaction.ExecContext(ctx, "UPDATE snapshots SET destroyed_on = coalesce(destroyed_on, ?) WHERE id = ?", day(audit.Day), id)
		if err := expectOneRow(result, err, ErrSnapshotUnknown); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, appendAudit(ctx, transaction, audit)
	})
	return err
}

func expectOneRow(result sql.Result, err, none error) error {
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err == nil && changed == 0 {
		return none
	}
	return err
}
