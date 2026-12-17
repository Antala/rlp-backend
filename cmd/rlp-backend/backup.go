package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/Antala/rlp-backend/internal/backup"
	"github.com/Antala/rlp-backend/internal/blob"
	"github.com/Antala/rlp-backend/internal/reconcile"
	"github.com/Antala/rlp-backend/internal/store"
)

func takeBackup(ctx context.Context, arguments []string, getenv func(string) string) error {
	if err := parseFlags(flag.NewFlagSet("backup", flag.ContinueOnError), arguments); err != nil {
		return err
	}
	directory, err := dataDirectory(getenv)
	if err != nil {
		return err
	}
	rows, blobs, release, err := openData(ctx, getenv)
	if err != nil {
		return err
	}
	defer release()

	return backUp(ctx, rows, blobs, directory, time.Now())
}

func backUp(ctx context.Context, rows *store.Store, blobs blob.Store, directory string, now time.Time) error {
	if err := backup.Take(ctx, rows, blobs, directory, now); err != nil {
		return err
	}
	return backup.Prune(ctx, blobs, now)
}

// backUpDaily takes a backup at once and then every 24 hours until ctx ends.
func backUpDaily(ctx context.Context, rows *store.Store, blobs blob.Store, directory string, logger *slog.Logger) {
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		if err := backUp(ctx, rows, blobs, directory, time.Now()); err != nil && ctx.Err() == nil {
			logger.Error("backup failed")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// restore replays the withdrawals made since a day's backup on a copy of it and gives the copy a new restore number, then puts that copy in place of the database.
func restore(ctx context.Context, arguments []string, getenv func(string) string, output io.Writer) error {
	flags := flag.NewFlagSet("restore", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	if err := flags.Parse(arguments); err != nil {
		return fmt.Errorf("%w: %v", errUsage, err)
	}
	directory, err := dataDirectory(getenv)
	if err != nil {
		return err
	}
	blobs, err := openBlobs(getenv, directory)
	if err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return listBackups(ctx, blobs)
	}
	day := flags.Arg(0)
	held, err := takeDataDirectory(directory)
	if err != nil {
		return err
	}
	defer held.Close()

	if err := backup.RemoveInterrupted(databasePath(directory)); err != nil {
		return err
	}

	// Replay and record on the restored copy, so that a restore that fails leaves the database as it was.
	var replayed int
	prepare := func(ctx context.Context, restored string) error {
		rows, err := store.Open(ctx, restored)
		if err != nil {
			return err
		}
		defer rows.Close()
		today := time.Now().UTC()
		replayed, err = reconcile.ReplayWithdrawals(ctx, rows, blobs, today)
		if err != nil {
			return err
		}
		if err := rows.NewRestoreNumber(ctx); err != nil {
			return err
		}
		return rows.AppendAudit(ctx, 0, "database-restore", day, today)
	}
	err = backup.Restore(ctx, blobs, day, databasePath(directory), prepare)
	if errors.Is(err, backup.ErrNoBackup) {
		return fmt.Errorf("no backup for %q", day)
	}
	if err != nil {
		return err
	}
	rows, err := store.Open(ctx, databasePath(directory))
	if err != nil {
		return err
	}
	defer rows.Close()

	// The server finishes any deletion that fails here when it next starts.
	if err := reconcile.DeleteQueued(ctx, rows, blobs); err != nil {
		return err
	}
	_, err = fmt.Fprintf(output, "replayed %d withdrawal(s) made since %s, then restored it\n", replayed, day)
	return err
}

// listBackups is a usage error naming the days that can be restored.
func listBackups(ctx context.Context, blobs blob.Store) error {
	days, err := backup.Days(ctx, blobs)
	if err != nil {
		return err
	}
	if len(days) == 0 {
		return fmt.Errorf("%w: give the day to restore; there are no backups", errUsage)
	}
	return fmt.Errorf("%w: give the day to restore, one of: %s", errUsage, strings.Join(days, " "))
}
