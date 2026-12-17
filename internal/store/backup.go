package store

import (
	"context"
	"database/sql"
	"os"
)

// CopyTo writes a consistent copy of the database to a new file at path, while writes go on.
// The copy holds no join codes, which would expire long before it could be restored.
func (store *Store) CopyTo(ctx context.Context, path string) error {
	if _, err := store.database.ExecContext(ctx, "VACUUM INTO ?", path); err != nil {
		return err
	}
	if err := deleteEnrolments(ctx, path); err != nil {
		os.Remove(path)
		os.Remove(path + "-journal")
		return err
	}
	return nil
}

// deleteEnrolments deletes the join codes from the database at path, then vacuums it so that no free page still holds them.
func deleteEnrolments(ctx context.Context, path string) error {
	// Keep the VACUUM's temporary space in memory, as the container's filesystem is read-only.
	database, err := sql.Open("sqlite", "file:"+path+"?_pragma=temp_store(2)")
	if err != nil {
		return err
	}
	defer database.Close()
	if _, err := database.ExecContext(ctx, "DELETE FROM enrolments"); err != nil {
		return err
	}
	_, err = database.ExecContext(ctx, "VACUUM")
	return err
}
