package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Antala/rlp-backend/internal/blob"
	"github.com/Antala/rlp-backend/internal/store"
)

func required(getenv func(string) string, name string) (string, error) {
	value := getenv(name)
	if value == "" {
		return "", fmt.Errorf("%s is not set", name)
	}
	return value, nil
}

// openData opens the database and blob store under RLP_DATA, creating them if need be.
func openData(ctx context.Context, getenv func(string) string) (*store.Store, *blob.FS, error) {
	directory, err := required(getenv, "RLP_DATA")
	if err != nil {
		return nil, nil, err
	}
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return nil, nil, err
	}
	rows, err := store.Open(ctx, filepath.Join(directory, "rlp.sqlite"))
	if err != nil {
		return nil, nil, err
	}
	return rows, blob.NewFS(filepath.Join(directory, "blobs")), nil
}

// parseFlags reports a bad flag as a usage error, without printing anything itself.
func parseFlags(flags *flag.FlagSet, arguments []string) error {
	flags.SetOutput(io.Discard)
	if err := flags.Parse(arguments); err != nil {
		return fmt.Errorf("%w: %v", errUsage, err)
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("%w: unexpected argument %q", errUsage, flags.Arg(0))
	}
	return nil
}
