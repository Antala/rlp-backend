//go:build s3

package blob

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"slices"
	"testing"

	"github.com/minio/minio-go/v7"
)

// newS3 makes an empty bucket on the server that make test-s3 starts, removing it when the test ends.
func newS3(t *testing.T) *S3 {
	t.Helper()
	config := S3Config{
		Endpoint:  os.Getenv("RLP_S3_TEST_ENDPOINT"),
		Region:    "us-east-1",
		Bucket:    "rlp-test-" + randomHex(t),
		AccessKey: os.Getenv("RLP_S3_TEST_ACCESS_KEY"),
		SecretKey: os.Getenv("RLP_S3_TEST_SECRET_KEY"),
	}
	if config.Endpoint == "" {
		t.Fatal("RLP_S3_TEST_ENDPOINT is not set; run make test-s3")
	}
	store, err := NewS3(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.createBucket(context.Background()); err != nil {
		t.Fatal(err)
	}
	bucket := store.bucket
	t.Cleanup(func() {
		ctx := context.Background()
		for object := range store.client.ListObjects(ctx, bucket, minio.ListObjectsOptions{Recursive: true}) {
			store.client.RemoveObject(ctx, bucket, object.Key, minio.RemoveObjectOptions{})
		}
		if err := store.client.RemoveBucket(ctx, bucket); err != nil {
			t.Errorf("removing the test bucket: %v", err)
		}
	})
	return store
}

func (store *S3) createBucket(ctx context.Context) error {
	return store.client.MakeBucket(ctx, store.bucket, minio.MakeBucketOptions{})
}

func randomHex(t *testing.T) string {
	t.Helper()
	buffer := make([]byte, 6)
	if _, err := rand.Read(buffer); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(buffer)
}

func TestS3PutThenOpen(t *testing.T) {
	store := newS3(t)

	put(t, store, "audio/a.wav", "first")

	if got := read(t, store, "audio/a.wav"); got != "first" {
		t.Errorf("content = %q, want first", got)
	}
}

func TestS3PutsAReaderOfUnknownLength(t *testing.T) {
	store := newS3(t)

	if err := store.Put(context.Background(), "backups/2026-12-15.sqlite", io.MultiReader(bytes.NewReader([]byte("fir")), bytes.NewReader([]byte("st")))); err != nil {
		t.Fatal(err)
	}

	if got := read(t, store, "backups/2026-12-15.sqlite"); got != "first" {
		t.Errorf("content = %q, want first", got)
	}
}

func TestS3PutReplaces(t *testing.T) {
	store := newS3(t)
	put(t, store, "audio/a.wav", "first")

	put(t, store, "audio/a.wav", "second")

	if got := read(t, store, "audio/a.wav"); got != "second" {
		t.Errorf("content = %q, want second", got)
	}
}

func TestS3OpenMissingIsNotFound(t *testing.T) {
	store := newS3(t)

	_, err := store.Open(context.Background(), "audio/missing.wav")

	if !errors.Is(err, ErrNotFound) {
		t.Errorf("error = %v, want ErrNotFound", err)
	}
}

func TestS3ListsKeysUnderAPrefixInOrder(t *testing.T) {
	store := newS3(t)
	put(t, store, "audio/b.wav", "")
	put(t, store, "audio/a.wav", "")
	put(t, store, "consent/spk-000000.wav", "")

	keys := list(t, store, "audio/")

	if !slices.Equal(keys, []string{"audio/a.wav", "audio/b.wav"}) {
		t.Errorf("keys = %v, want audio/a.wav, audio/b.wav", keys)
	}
}

func TestS3ListOfAnEmptyPrefixIsEmpty(t *testing.T) {
	store := newS3(t)

	if keys := list(t, store, "withdrawals/"); len(keys) != 0 {
		t.Errorf("keys = %v, want none", keys)
	}
}

func TestS3Delete(t *testing.T) {
	store := newS3(t)
	put(t, store, "audio/a.wav", "")

	if err := store.Delete(context.Background(), "audio/a.wav"); err != nil {
		t.Fatal(err)
	}

	if keys := list(t, store, "audio/"); len(keys) != 0 {
		t.Errorf("keys = %v, want none", keys)
	}
}

func TestS3DeleteOfAMissingKeySucceeds(t *testing.T) {
	store := newS3(t)

	if err := store.Delete(context.Background(), "audio/missing.wav"); err != nil {
		t.Errorf("error = %v, want none", err)
	}
}

func TestS3RefusesAnInvalidKey(t *testing.T) {
	store := newS3(t)

	for _, key := range []string{"", "../a.wav", "/etc/passwd", "audio//a.wav", "audio/.a.wav", "audio/"} {
		err := store.Put(context.Background(), key, bytes.NewReader(nil))

		if !errors.Is(err, ErrInvalidKey) {
			t.Errorf("%q: error = %v, want ErrInvalidKey", key, err)
		}
	}
}

func TestS3ReportsAMissingBucket(t *testing.T) {
	store := newS3(t)
	store.bucket = "rlp-missing-" + randomHex(t)

	if _, err := store.List(context.Background(), "audio/"); err == nil {
		t.Error("listed a bucket that does not exist")
	}
}
