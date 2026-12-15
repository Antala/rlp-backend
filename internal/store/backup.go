package store

import "context"

// CopyTo writes a consistent copy of the database to a new file at path, while writes go on.
func (store *Store) CopyTo(ctx context.Context, path string) error {
	_, err := store.database.ExecContext(ctx, "VACUUM INTO ?", path)
	return err
}
