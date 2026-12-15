// Package reconcile makes the blob store match the rows: withdrawn audio deleted, withdrawals marked for restores, orphans swept.
package reconcile

import (
	"bytes"
	"context"
	"errors"
	"slices"

	"github.com/Antala/rlp-backend/internal/blob"
)

// Rows is what reconciling needs from the row store.
type Rows interface {
	BlobDeletions(ctx context.Context) ([]string, error)
	ForgetBlobDeletion(ctx context.Context, key string) error
	ListedBlobs(ctx context.Context) (map[string]bool, error)
	WithdrawnSpeakers(ctx context.Context) ([]string, error)
}

// Run does every step, each one whatever the others return, and returns every error. Each step is safe to repeat.
func Run(ctx context.Context, rows Rows, blobs blob.Store) error {
	return errors.Join(
		MarkWithdrawals(ctx, rows, blobs),
		DeleteQueued(ctx, rows, blobs),
		DeleteUnlisted(ctx, rows, blobs),
	)
}

// DeleteQueued deletes each blob queued for deletion, then takes it off the queue.
// A blob that fails to delete stays queued, and the rest are still deleted.
func DeleteQueued(ctx context.Context, rows Rows, blobs blob.Store) error {
	keys, err := rows.BlobDeletions(ctx)
	if err != nil {
		return err
	}
	var failures []error
	for _, key := range keys {
		if err := blobs.Delete(ctx, key); err != nil {
			failures = append(failures, err)
			continue
		}
		if err := rows.ForgetBlobDeletion(ctx, key); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

// MarkWithdrawals writes an empty withdrawals/<speaker> object for each tombstone, so that a database restored from backup can replay the withdrawals made since.
func MarkWithdrawals(ctx context.Context, rows Rows, blobs blob.Store) error {
	speakers, err := rows.WithdrawnSpeakers(ctx)
	if err != nil {
		return err
	}
	marked, err := blobs.List(ctx, "withdrawals/")
	if err != nil {
		return err
	}

	for _, speaker := range speakers {
		key := "withdrawals/" + speaker
		if slices.Contains(marked, key) {
			continue
		}
		if err := blobs.Put(ctx, key, bytes.NewReader(nil)); err != nil {
			return err
		}
	}
	return nil
}

// DeleteUnlisted deletes audio and spoken consent that no row names.
func DeleteUnlisted(ctx context.Context, rows Rows, blobs blob.Store) error {
	// List the blobs before the rows. This assumes a blob is only ever written after its row, so a blob listed here whose row is gone by the time the rows are read is a true orphan.
	var stored []string
	for _, prefix := range []string{"audio/", "consent/"} {
		keys, err := blobs.List(ctx, prefix)
		if err != nil {
			return err
		}
		stored = append(stored, keys...)
	}
	listed, err := rows.ListedBlobs(ctx)
	if err != nil {
		return err
	}

	var failures []error
	for _, key := range stored {
		if listed[key] {
			continue
		}
		if err := blobs.Delete(ctx, key); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
