package reconcile

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/Antala/rlp-backend/internal/blob"
	"github.com/Antala/rlp-backend/internal/record"
)

// ErrBadMarker is an object under withdrawals/ that names no speaker.
var ErrBadMarker = errors.New("reconcile: a withdrawal marker names no speaker")

// Withdrawer is what replaying withdrawals needs from the row store.
type Withdrawer interface {
	WithdrawnSpeakers(ctx context.Context) ([]string, error)
	ReplayWithdrawal(ctx context.Context, speaker string, today time.Time) error
}

// ReplayWithdrawals withdraws, as of today, each speaker with a withdrawals/<speaker> marker who has no tombstone, as in a database restored from backup.
// It returns how many it withdrew. Deleting their audio is left to DeleteQueued.
func ReplayWithdrawals(ctx context.Context, rows Withdrawer, blobs blob.Store, today time.Time) (int, error) {
	markers, err := blobs.List(ctx, "withdrawals/")
	if err != nil {
		return 0, err
	}
	withdrawn, err := rows.WithdrawnSpeakers(ctx)
	if err != nil {
		return 0, err
	}

	replayed := 0
	for _, marker := range markers {
		speaker := strings.TrimPrefix(marker, "withdrawals/")
		if !record.IsSpeakerID(speaker) {
			return replayed, ErrBadMarker
		}
		if slices.Contains(withdrawn, speaker) {
			continue
		}
		if err := rows.ReplayWithdrawal(ctx, speaker, today); err != nil {
			return replayed, err
		}
		replayed++
	}
	return replayed, nil
}
