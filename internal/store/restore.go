package store

import "context"

// RestoreNumber is the database's restore number: 32 lowercase hex digits, drawn at random when the database is created and again at each restore.
func (store *Store) RestoreNumber(ctx context.Context) (string, error) {
	var number string
	err := store.database.QueryRowContext(ctx, "SELECT number FROM restore_number").Scan(&number)
	return number, err
}

// NewRestoreNumber replaces the restore number with a new random one.
func (store *Store) NewRestoreNumber(ctx context.Context) error {
	_, err := store.database.ExecContext(ctx, "UPDATE restore_number SET number = lower(hex(randomblob(16)))")
	return err
}
