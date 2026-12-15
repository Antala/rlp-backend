package snapshot

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/Antala/rlp-backend/internal/blob"
	"github.com/Antala/rlp-backend/internal/store"
)

// rlp-asr refuses a member larger than these, uncompressed.
var (
	jsonlSizeLimit = 20 << 20
	audioSizeLimit = 50 << 20
)

var ErrTooLarge = errors.New("snapshot: a member is larger than rlp-asr accepts")

// Rows is what a snapshot needs from the row store.
type Rows interface {
	Contents(ctx context.Context) (store.Contents, error)
	RecordSnapshot(ctx context.Context, takenOn time.Time, speakers []string) error
}

// Write writes the snapshot to out and records it in the register.
// Every member is dated midnight on the day of takenOn, so the zip carries no upload times.
func Write(ctx context.Context, rows Rows, blobs blob.Store, out io.Writer, takenOn time.Time) error {
	contents, err := rows.Contents(ctx)
	if err != nil {
		return err
	}
	plan := PlanFrom(contents)
	midnight := time.Date(takenOn.Year(), takenOn.Month(), takenOn.Day(), 0, 0, 0, 0, takenOn.Location())

	if err := writeZip(ctx, plan, blobs, out, midnight); err != nil {
		return err
	}
	return rows.RecordSnapshot(ctx, takenOn, plan.SpeakersHeld())
}

func writeZip(ctx context.Context, plan Plan, blobs blob.Store, out io.Writer, midnight time.Time) error {
	archive := zip.NewWriter(out)
	members := []struct {
		name  string
		lines func() ([]byte, error)
	}{
		{"manifest.jsonl", func() ([]byte, error) { return jsonLines(plan.Recordings) }},
		{"speakers.jsonl", func() ([]byte, error) { return jsonLines(plan.Speakers) }},
		{"validations.jsonl", func() ([]byte, error) { return jsonLines(plan.Validations) }},
	}
	for _, member := range members {
		content, err := member.lines()
		if err != nil {
			return err
		}
		if err := addMember(archive, member.name, content, jsonlSizeLimit, midnight); err != nil {
			return err
		}
	}

	var keys []string
	for _, recording := range plan.Recordings {
		keys = append(keys, recording.Audio)
	}
	keys = append(keys, plan.ConsentAudio...)
	for _, key := range keys {
		content, err := readBlob(ctx, blobs, key)
		if err != nil {
			return err
		}
		if err := addMember(archive, key, content, audioSizeLimit, midnight); err != nil {
			return err
		}
	}
	return archive.Close()
}

// jsonLines encodes each element of a slice as one line of JSON.
func jsonLines[T any](rows []T) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	for _, row := range rows {
		if err := encoder.Encode(row); err != nil {
			return nil, err
		}
	}
	return buffer.Bytes(), nil
}

// addMember stores content uncompressed, so no member can trip rlp-asr's compression ratio limit.
func addMember(archive *zip.Writer, name string, content []byte, limit int, modified time.Time) error {
	if len(content) > limit {
		return ErrTooLarge
	}
	writer, err := archive.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store, Modified: modified})
	if err != nil {
		return err
	}
	_, err = writer.Write(content)
	return err
}

func readBlob(ctx context.Context, blobs blob.Store, key string) ([]byte, error) {
	reader, err := blobs.Open(ctx, key)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	return io.ReadAll(reader)
}
