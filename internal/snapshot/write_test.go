package snapshot

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Antala/rlp-backend/internal/blob"
	"github.com/Antala/rlp-backend/internal/record"
	"github.com/Antala/rlp-backend/internal/recordtest"
	"github.com/Antala/rlp-backend/internal/store"
	"github.com/Antala/rlp-backend/internal/wavtest"
)

var takenOn = time.Date(2026, 12, 15, 14, 45, 0, 0, time.UTC)

type fixture struct {
	rows   *store.Store
	blobs  *blob.FS
	device store.DeviceID
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	directory := t.TempDir()
	rows, err := store.Open(context.Background(), filepath.Join(directory, "rlp.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rows.Close() })
	device, err := rows.CreateDevice(context.Background(), "Phone 1", []byte("token hash"), takenOn)
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{rows: rows, blobs: blob.NewFS(filepath.Join(directory, "blobs")), device: device}
}

func (f *fixture) must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) speaker(t *testing.T, speaker record.Speaker) {
	t.Helper()
	_, err := f.rows.PutSpeaker(context.Background(), f.device, speaker, takenOn)
	f.must(t, err)
}

// recordingWithAudio stores a recording and its audio, and returns the audio.
func (f *fixture) recordingWithAudio(t *testing.T, recording record.Recording) []byte {
	t.Helper()
	_, err := f.rows.PutRecording(context.Background(), f.device, recording)
	f.must(t, err)
	audio := wavtest.Sine(recording.DurationSeconds)
	f.must(t, f.blobs.Put(context.Background(), recording.Audio, bytes.NewReader(audio)))
	f.must(t, f.rows.MarkRecordingAudio(context.Background(), f.device, recording.ID, "digest"))
	return audio
}

func (f *fixture) consentAudio(t *testing.T, speaker record.Speaker) []byte {
	t.Helper()
	audio := wavtest.Sine(3)
	f.must(t, f.blobs.Put(context.Background(), *speaker.ConsentAudio, bytes.NewReader(audio)))
	f.must(t, f.rows.MarkConsentAudio(context.Background(), f.device, speaker.Speaker, "digest"))
	return audio
}

func (f *fixture) write(t *testing.T) *zip.Reader {
	t.Helper()
	var buffer bytes.Buffer
	f.must(t, Write(context.Background(), f.rows, f.blobs, &buffer, takenOn))
	archive, err := zip.NewReader(bytes.NewReader(buffer.Bytes()), int64(buffer.Len()))
	f.must(t, err)
	return archive
}

func readMember(t *testing.T, archive *zip.Reader, name string) []byte {
	t.Helper()
	member, err := archive.Open(name)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	defer member.Close()
	var buffer bytes.Buffer
	if _, err := buffer.ReadFrom(member); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func readLines(t *testing.T, archive *zip.Reader, name string) []map[string]any {
	t.Helper()
	content := readMember(t, archive, name)
	if len(content) > 0 && !bytes.HasSuffix(content, []byte("\n")) {
		t.Errorf("%s does not end in a newline", name)
	}
	lines := []map[string]any{}
	scanner := bufio.NewScanner(bytes.NewReader(content))
	for scanner.Scan() {
		var line map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &line); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		lines = append(lines, line)
	}
	return lines
}

// fixtureTypes reads the README's example row for a member: each key, with the JSON types its value may take.
func fixtureTypes(t *testing.T, index int) map[string][]string {
	t.Helper()
	content, err := os.ReadFile("testdata/readme_rows.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var example map[string]any
	if err := json.Unmarshal([]byte(strings.Split(string(content), "\n")[index]), &example); err != nil {
		t.Fatal(err)
	}
	types := map[string][]string{}
	for key, value := range example {
		types[key] = []string{jsonType(value)}
		if text, isText := value.(string); isText && strings.HasSuffix(text, " or null") {
			types[key] = append(types[key], "null")
		}
	}
	return types
}

func jsonType(value any) string {
	switch value.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "boolean"
	case []any:
		return "array"
	default:
		return "object"
	}
}

func expectRowsMatchTheReadme(t *testing.T, name string, rows []map[string]any, fixture int) {
	t.Helper()
	types := fixtureTypes(t, fixture)
	for _, row := range rows {
		if len(row) != len(types) {
			t.Errorf("%s row has %d keys, want %d", name, len(row), len(types))
		}
		for key, allowed := range types {
			value, present := row[key]
			if !present {
				t.Errorf("%s row has no %s", name, key)
				continue
			}
			if !slices.Contains(allowed, jsonType(value)) {
				t.Errorf("%s.%s is %s, want %v", name, key, jsonType(value), allowed)
			}
		}
	}
}

func TestWriteMatchesTheAppsExportFormat(t *testing.T) {
	f := newFixture(t)
	speaker := recordtest.Speaker()
	validator := recordtest.Speaker()
	validator.ConsentAudio = nil
	validator.ConsentVersion = nil
	withdrawn := recordtest.Speaker()
	f.speaker(t, speaker)
	f.speaker(t, validator)
	f.speaker(t, withdrawn)
	recording := recordtest.Recording(speaker.Speaker)
	audio := f.recordingWithAudio(t, recording)
	consent := f.consentAudio(t, speaker)
	correction := "A corrected made-up sentence"
	_, err := f.rows.PutValidation(context.Background(), f.device, record.Validation{Recording: recording.ID, Validator: validator.Speaker, Verdict: "bad", CorrectedText: &correction})
	f.must(t, err)
	f.speaker(t, recordtest.Withdrawal(withdrawn))

	archive := f.write(t)

	var names []string
	for _, member := range archive.File {
		names = append(names, member.Name)
		if !member.Modified.Equal(time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)) {
			t.Errorf("%s is dated %v, want midnight of the snapshot day", member.Name, member.Modified)
		}
		limit := uint64(audioSizeLimit)
		if strings.HasSuffix(member.Name, ".jsonl") {
			limit = uint64(jsonlSizeLimit)
		}
		if member.UncompressedSize64 > limit {
			t.Errorf("%s is %d bytes, over rlp-asr's limit of %d", member.Name, member.UncompressedSize64, limit)
		}
	}
	want := []string{"manifest.jsonl", "speakers.jsonl", "validations.jsonl", recording.Audio, *speaker.ConsentAudio}
	if !slices.Equal(names, want) {
		t.Fatalf("members = %v, want %v", names, want)
	}
	manifest := readLines(t, archive, "manifest.jsonl")
	speakers := readLines(t, archive, "speakers.jsonl")
	validations := readLines(t, archive, "validations.jsonl")
	expectRowsMatchTheReadme(t, "manifest.jsonl", manifest, 0)
	expectRowsMatchTheReadme(t, "speakers.jsonl", speakers, 1)
	expectRowsMatchTheReadme(t, "validations.jsonl", validations, 2)
	if len(manifest) != 1 || len(speakers) != 3 || len(validations) != 1 {
		t.Errorf("%d recordings, %d speakers, %d validations; want 1, 3, 1", len(manifest), len(speakers), len(validations))
	}
	wantWithdrawn := map[string]any{"speaker": withdrawn.Speaker, "variety": withdrawn.Variety, "scopes": []any{}, "consent_audio": nil, "consented_on": withdrawn.ConsentedOn, "consent_version": *withdrawn.ConsentVersion, "withdrawn": true}
	if !reflect.DeepEqual(speakers[2], wantWithdrawn) {
		t.Errorf("withdrawn row = %v, want %v", speakers[2], wantWithdrawn)
	}
	if !bytes.Equal(readMember(t, archive, recording.Audio), audio) || !bytes.Equal(readMember(t, archive, *speaker.ConsentAudio), consent) {
		t.Error("audio differs from what was stored")
	}
}

func TestWriteRecordsTheSnapshotAgainstTheSpeakersItHolds(t *testing.T) {
	f := newFixture(t)
	speaker := recordtest.Speaker()
	withdrawn := recordtest.Speaker()
	f.speaker(t, speaker)
	f.speaker(t, withdrawn)
	f.speaker(t, recordtest.Withdrawal(withdrawn))
	register := &registerSpy{Store: f.rows}

	f.must(t, Write(context.Background(), register, f.blobs, &bytes.Buffer{}, takenOn))

	if !register.takenOn.Equal(takenOn) || !slices.Equal(register.speakers, []string{speaker.Speaker}) {
		t.Errorf("recorded %v with %v, want %v with only the speaker who has not withdrawn", register.takenOn, register.speakers, takenOn)
	}
}

// registerSpy reads the store's rows and keeps what Write records.
type registerSpy struct {
	*store.Store
	takenOn  time.Time
	speakers []string
}

func (spy *registerSpy) RecordSnapshot(ctx context.Context, takenOn time.Time, speakers []string) error {
	spy.takenOn, spy.speakers = takenOn, speakers
	return nil
}

func TestWriteRefusesAJSONLMemberOverRlpAsrsLimit(t *testing.T) {
	f := newFixture(t)
	f.speaker(t, recordtest.Speaker())
	original := jsonlSizeLimit
	jsonlSizeLimit = 100
	t.Cleanup(func() { jsonlSizeLimit = original })

	err := Write(context.Background(), f.rows, f.blobs, &bytes.Buffer{}, takenOn)

	if !errors.Is(err, ErrTooLarge) {
		t.Errorf("error = %v, want ErrTooLarge", err)
	}
}

func TestWriteFailsWhenStoredAudioIsMissing(t *testing.T) {
	f := newFixture(t)
	speaker := recordtest.Speaker()
	f.speaker(t, speaker)
	recording := recordtest.Recording(speaker.Speaker)
	f.recordingWithAudio(t, recording)
	f.must(t, f.blobs.Delete(context.Background(), recording.Audio))

	err := Write(context.Background(), f.rows, f.blobs, &bytes.Buffer{}, takenOn)

	if !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("error = %v, want the missing blob", err)
	}
}

func TestWriteListsASnapshotHoldingACheckOnTheCheckersWithdrawal(t *testing.T) {
	f := newFixture(t)
	speaker := recordtest.Speaker()
	checker := recordtest.Speaker()
	recording := recordtest.Recording(speaker.Speaker)
	f.speaker(t, speaker)
	f.speaker(t, checker)
	f.recordingWithAudio(t, recording)
	_, err := f.rows.PutValidation(context.Background(), f.device, recordtest.Validation(recording.ID, checker.Speaker))
	f.must(t, err)
	f.write(t)

	f.speaker(t, recordtest.Withdrawal(checker))
	withdrawals, err := f.rows.Withdrawals(context.Background())

	f.must(t, err)
	if len(withdrawals) != 1 || withdrawals[0].Speaker != checker.Speaker || !slices.Equal(withdrawals[0].SnapshotsHolding, []int64{1}) {
		t.Errorf("withdrawals = %+v, want the checker's, with the snapshot holding their check", withdrawals)
	}
}
