package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"

	"github.com/Antala/rlp-backend/internal/blob"
	"github.com/Antala/rlp-backend/internal/lock"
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

// openBlobs opens the blob store RLP_BLOB names: fs, the default, under directory, or s3 as the RLP_S3_ settings name it.
func openBlobs(getenv func(string) string, directory string) (blob.Store, error) {
	switch getenv("RLP_BLOB") {
	case "", "fs":
		return blob.NewFS(filepath.Join(directory, "blobs")), nil
	case "s3":
		return openS3(getenv)
	default:
		return nil, fmt.Errorf("RLP_BLOB must be fs or s3")
	}
}

func openS3(getenv func(string) string) (blob.Store, error) {
	config := blob.S3Config{Region: getenv("RLP_S3_REGION")}
	settings := []struct {
		name  string
		value *string
	}{
		{"RLP_S3_ENDPOINT", &config.Endpoint},
		{"RLP_S3_BUCKET", &config.Bucket},
		{"RLP_S3_ACCESS_KEY", &config.AccessKey},
		{"RLP_S3_SECRET_KEY", &config.SecretKey},
	}
	for _, setting := range settings {
		value, err := required(getenv, setting.name)
		if err != nil {
			return nil, err
		}
		*setting.value = value
	}
	return blob.NewS3(config)
}

// openData opens the database and blob store under RLP_DATA, creating them if need be.
// It shares the data directory with every other command but restore until release is called, which also closes the database.
func openData(ctx context.Context, getenv func(string) string) (rows *store.Store, blobs blob.Store, release func(), err error) {
	directory, err := dataDirectory(getenv)
	if err != nil {
		return nil, nil, nil, err
	}
	blobs, err = openBlobs(getenv, directory)
	if err != nil {
		return nil, nil, nil, err
	}
	held, err := shareDataDirectory(directory)
	if err != nil {
		return nil, nil, nil, err
	}
	rows, err = store.Open(ctx, databasePath(directory))
	if err != nil {
		held.Close()
		return nil, nil, nil, err
	}
	release = func() {
		rows.Close()
		held.Close()
	}
	return rows, blobs, release, nil
}

// errInUse is a data directory that a restore holds, or that something holds while a restore is wanted.
var errInUse = errors.New("RLP_DATA is in use, and a restore needs it to itself")

// takeDataDirectory keeps every other command out of directory until the returned closer is closed.
func takeDataDirectory(directory string) (io.Closer, error) {
	held, err := lock.Take(lockPath(directory))
	if errors.Is(err, lock.ErrHeld) {
		return nil, errInUse
	}
	return held, err
}

// shareDataDirectory keeps any restore out of directory until the returned closer is closed.
func shareDataDirectory(directory string) (io.Closer, error) {
	held, err := lock.Share(lockPath(directory))
	if errors.Is(err, lock.ErrHeld) {
		return nil, errInUse
	}
	return held, err
}

func lockPath(directory string) string {
	return filepath.Join(directory, "rlp.lock")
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
