package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/Antala/rlp-backend/internal/snapshot"
)

// takeSnapshot writes a snapshot to a new file, readable only by its owner, and records it in the register.
func takeSnapshot(ctx context.Context, arguments []string, getenv func(string) string) error {
	flags := flag.NewFlagSet("snapshot", flag.ContinueOnError)
	out := flags.String("out", "", "the zip to create; it must not exist")
	if err := parseFlags(flags, arguments); err != nil {
		return err
	}
	if *out == "" {
		return fmt.Errorf("%w: --out is required", errUsage)
	}
	rows, blobs, release, err := openData(ctx, getenv)
	if err != nil {
		return err
	}
	defer release()

	file, err := os.OpenFile(*out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := snapshot.Write(ctx, rows, blobs, file, time.Now()); err != nil {
		file.Close()
		os.Remove(*out)
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}
