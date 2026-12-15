// Package blob keeps audio and spoken consent by key, such as audio/<id>.wav.
package blob

import (
	"context"
	"errors"
	"io"
	"regexp"
	"strings"
)

var (
	ErrNotFound   = errors.New("blob: not found")
	ErrInvalidKey = errors.New("blob: invalid key")
)

// A key segment never starts with a dot, so no key can name a parent directory or an unfinished write.
var segmentPattern = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]*$`)

type Store interface {
	// Put replaces any content under key, so that a reader sees either the old content or all of the new.
	Put(ctx context.Context, key string, content io.Reader) error
	// Open fails with ErrNotFound when nothing is stored under key.
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	// Delete succeeds when nothing is stored under key.
	Delete(ctx context.Context, key string) error
	// List returns the keys under prefix, such as "audio/", in order.
	List(ctx context.Context, prefix string) ([]string, error)
}

func checkKey(key string) error {
	for segment := range strings.SplitSeq(key, "/") {
		if !segmentPattern.MatchString(segment) {
			return ErrInvalidKey
		}
	}
	return nil
}

func checkPrefix(prefix string) error {
	if !strings.HasSuffix(prefix, "/") {
		return ErrInvalidKey
	}
	return checkKey(strings.TrimSuffix(prefix, "/"))
}
