package store

import (
	"context"
	"database/sql"
)

func queueBlobDeletion(ctx context.Context, transaction *sql.Tx, key string) error {
	_, err := transaction.ExecContext(ctx, "INSERT OR IGNORE INTO blob_deletions (key) VALUES (?)", key)
	return err
}

// BlobDeletions lists the blob keys queued for deletion, in order.
func (store *Store) BlobDeletions(ctx context.Context) ([]string, error) {
	return queryStrings(ctx, store.database, "SELECT key FROM blob_deletions ORDER BY key")
}

// ForgetBlobDeletion takes a key off the queue once its blob is gone.
func (store *Store) ForgetBlobDeletion(ctx context.Context, key string) error {
	_, err := store.database.ExecContext(ctx, "DELETE FROM blob_deletions WHERE key = ?", key)
	return err
}

// ListedBlobs is the set of audio and spoken consent keys that the rows name.
func (store *Store) ListedBlobs(ctx context.Context) (map[string]bool, error) {
	keys, err := queryStrings(ctx, store.database, `
		SELECT json_extract(row, '$.audio') FROM recordings
		UNION
		SELECT json_extract(row, '$.consent_audio') FROM speakers WHERE json_extract(row, '$.consent_audio') IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	listed := make(map[string]bool, len(keys))
	for _, key := range keys {
		listed[key] = true
	}
	return listed, nil
}

// WithdrawnSpeakers lists every tombstoned speaker id, in order.
func (store *Store) WithdrawnSpeakers(ctx context.Context) ([]string, error) {
	return queryStrings(ctx, store.database, "SELECT speaker FROM tombstones ORDER BY speaker")
}

func queryStrings(ctx context.Context, database querier, query string) ([]string, error) {
	rows, err := database.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	values := []string{}
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}
