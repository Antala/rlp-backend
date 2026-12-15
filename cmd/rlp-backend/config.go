package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/url"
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

// dataDirectory is RLP_DATA, created if need be.
func dataDirectory(getenv func(string) string) (string, error) {
	directory, err := required(getenv, "RLP_DATA")
	if err != nil {
		return "", err
	}
	return directory, os.MkdirAll(directory, 0o700)
}

func openBlobs(directory string) blob.Store {
	return blob.NewFS(filepath.Join(directory, "blobs"))
}

// openData opens the database and blob store under RLP_DATA, creating them if need be.
func openData(ctx context.Context, getenv func(string) string) (*store.Store, blob.Store, error) {
	directory, err := dataDirectory(getenv)
	if err != nil {
		return nil, nil, err
	}
	rows, err := store.Open(ctx, databasePath(directory))
	if err != nil {
		return nil, nil, err
	}
	return rows, openBlobs(directory), nil
}

func databasePath(directory string) string {
	return filepath.Join(directory, "rlp.sqlite")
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

// adminListenAddress keeps the dashboard on this machine unless RLP_ADMIN_LISTEN says otherwise.
func adminListenAddress(getenv func(string) string) string {
	if address := getenv("RLP_ADMIN_LISTEN"); address != "" {
		return address
	}
	return "localhost:8081"
}

// dashboardURL is RLP_ADMIN_URL, or http:// and the admin listen address.
func dashboardURL(getenv func(string) string) (*url.URL, error) {
	text := getenv("RLP_ADMIN_URL")
	if text == "" {
		text = "http://" + adminListenAddress(getenv)
	}
	parsed, err := url.Parse(text)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || (parsed.Path != "" && parsed.Path != "/") {
		return nil, fmt.Errorf("RLP_ADMIN_URL must be an origin such as https://admin.rlp.example")
	}
	parsed.Path = ""
	return parsed, nil
}
