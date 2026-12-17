package store

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Antala/rlp-backend/internal/record"
	"github.com/Antala/rlp-backend/internal/recordtest"
)

var today = time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)

func openStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(context.Background(), filepath.Join(t.TempDir(), "rlp.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func createDevice(t *testing.T, store *Store, label string) DeviceID {
	t.Helper()
	device, err := store.CreateDevice(context.Background(), label, []byte(label), today)
	if err != nil {
		t.Fatal(err)
	}
	return device
}

func count(t *testing.T, store *Store, query string, arguments ...any) int {
	t.Helper()
	var total int
	if err := store.database.QueryRow(query, arguments...).Scan(&total); err != nil {
		t.Fatal(err)
	}
	return total
}

func expectResult(t *testing.T, result Result, err error, want Result) {
	t.Helper()
	if err != nil {
		t.Fatalf("error = %v, want %s", err, want)
	}
	if result != want {
		t.Fatalf("result = %s, want %s", result, want)
	}
}

func expectError(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want %v", err, want)
	}
}

func expectRecordError(t *testing.T, err error, code, field string) {
	t.Helper()
	var recordError *record.Error
	if !errors.As(err, &recordError) || recordError.Code != code || recordError.Field != field {
		t.Fatalf("error = %v, want %s on %s", err, code, field)
	}
}

func givenSpeaker(t *testing.T, store *Store, device DeviceID, speaker record.Speaker) {
	t.Helper()
	if _, err := store.PutSpeaker(context.Background(), device, speaker, today); err != nil {
		t.Fatal(err)
	}
}

func givenRecording(t *testing.T, store *Store, device DeviceID, recording record.Recording) {
	t.Helper()
	if _, err := store.PutRecording(context.Background(), device, recording); err != nil {
		t.Fatal(err)
	}
}

func givenValidation(t *testing.T, store *Store, device DeviceID, validation record.Validation) {
	t.Helper()
	if _, err := store.PutValidation(context.Background(), device, validation); err != nil {
		t.Fatal(err)
	}
}

// seed stores a speaker with one recording from device.
func seed(t *testing.T, store *Store, device DeviceID) (record.Speaker, record.Recording) {
	t.Helper()
	speaker := recordtest.Speaker()
	recording := recordtest.Recording(speaker.Speaker)
	givenSpeaker(t, store, device, speaker)
	givenRecording(t, store, device, recording)
	return speaker, recording
}

func TestOpenAppliesEachMigrationOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rlp.sqlite")
	for range 2 {
		store, err := Open(context.Background(), path)
		if err != nil {
			t.Fatal(err)
		}
		if version := count(t, store, "PRAGMA user_version"); version != len(migrations) {
			t.Errorf("user_version = %d, want %d", version, len(migrations))
		}
		store.Close()
	}
}

func TestOpenEnforcesForeignKeys(t *testing.T) {
	store := openStore(t)

	if enabled := count(t, store, "PRAGMA foreign_keys"); enabled != 1 {
		t.Errorf("foreign_keys = %d, want 1", enabled)
	}
}

func TestOpenKeepsTemporaryFilesInMemory(t *testing.T) {
	store := openStore(t)

	if place := count(t, store, "PRAGMA temp_store"); place != 2 {
		t.Errorf("temp_store = %d, want 2", place)
	}
}

func TestPutSpeakerStoresThenIsUnchanged(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	speaker := recordtest.Speaker()

	result, err := store.PutSpeaker(context.Background(), device, speaker, today)
	expectResult(t, result, err, Stored)

	result, err = store.PutSpeaker(context.Background(), device, speaker, today)
	expectResult(t, result, err, Unchanged)
}

func TestPutSpeakerReplacesChangedScopes(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	speaker := recordtest.Speaker()
	givenSpeaker(t, store, device, speaker)
	speaker.Scopes = []string{"share"}

	result, err := store.PutSpeaker(context.Background(), device, speaker, today)

	expectResult(t, result, err, Stored)
	stored, _, err := readSpeaker(context.Background(), store.database, speaker.Speaker)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(stored.Scopes, []string{"share"}) {
		t.Errorf("scopes = %v, want share", stored.Scopes)
	}
}

func TestPutSpeakerRefusesAChangedVariety(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	speaker := recordtest.Speaker()
	givenSpeaker(t, store, device, speaker)
	speaker.Variety = "eky"

	_, err := store.PutSpeaker(context.Background(), device, speaker, today)

	expectRecordError(t, err, record.CodeImmutable, "variety")
}

func TestPutSpeakerFromAnotherDeviceIsRefused(t *testing.T) {
	store := openStore(t)
	owner := createDevice(t, store, "Phone 1")
	other := createDevice(t, store, "Phone 2")
	speaker := recordtest.Speaker()
	givenSpeaker(t, store, owner, speaker)
	speaker.Scopes = []string{"share"}

	_, err := store.PutSpeaker(context.Background(), other, speaker, today)

	expectError(t, err, ErrOwnedElsewhere)
}

func TestDroppingSpokenConsentQueuesItsDeletion(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	speaker := recordtest.Speaker()
	givenSpeaker(t, store, device, speaker)
	speaker.ConsentAudio = nil

	givenSpeaker(t, store, device, speaker)

	deletions, err := store.BlobDeletions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(deletions, []string{"consent/" + speaker.Speaker + ".wav"}) {
		t.Errorf("deletions = %v, want the spoken consent", deletions)
	}
}

func TestPutRecordingStoresThenIsUnchangedThenReplaces(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	speaker := recordtest.Speaker()
	givenSpeaker(t, store, device, speaker)
	recording := recordtest.Recording(speaker.Speaker)

	result, err := store.PutRecording(context.Background(), device, recording)
	expectResult(t, result, err, Stored)

	result, err = store.PutRecording(context.Background(), device, recording)
	expectResult(t, result, err, Unchanged)

	recording.Text = "A corrected made-up sentence"
	result, err = store.PutRecording(context.Background(), device, recording)
	expectResult(t, result, err, Stored)
}

func TestPutRecordingNeedsAKnownSpeaker(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")

	_, err := store.PutRecording(context.Background(), device, recordtest.Recording(recordtest.SpeakerID()))

	expectError(t, err, ErrSpeakerUnknown)
}

func TestPutRecordingRefusesADayBeforeConsent(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	speaker := recordtest.Speaker()
	givenSpeaker(t, store, device, speaker)
	recording := recordtest.Recording(speaker.Speaker)
	recording.RecordedOn = "2026-11-30"

	_, err := store.PutRecording(context.Background(), device, recording)

	expectRecordError(t, err, record.CodeInvalid, "recorded_on")
}

func TestPutRecordingRefusesAChangedSpeaker(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	_, recording := seed(t, store, device)
	other := recordtest.Speaker()
	givenSpeaker(t, store, device, other)
	recording.Speaker = other.Speaker

	_, err := store.PutRecording(context.Background(), device, recording)

	expectRecordError(t, err, record.CodeImmutable, "speaker")
}

func TestPutRecordingOfAnotherDevicesSpeakerIsRefused(t *testing.T) {
	store := openStore(t)
	owner := createDevice(t, store, "Phone 1")
	other := createDevice(t, store, "Phone 2")
	speaker := recordtest.Speaker()
	givenSpeaker(t, store, owner, speaker)

	_, err := store.PutRecording(context.Background(), other, recordtest.Recording(speaker.Speaker))

	expectError(t, err, ErrOwnedElsewhere)
}

func TestPutRecordingOwnedByAnotherDeviceIsRefused(t *testing.T) {
	store := openStore(t)
	owner := createDevice(t, store, "Phone 1")
	other := createDevice(t, store, "Phone 2")
	_, recording := seed(t, store, owner)
	otherSpeaker := recordtest.Speaker()
	givenSpeaker(t, store, other, otherSpeaker)
	recording.Speaker = otherSpeaker.Speaker

	_, err := store.PutRecording(context.Background(), other, recording)

	expectError(t, err, ErrOwnedElsewhere)
}

func TestPutValidationStoresThenIsUnchangedThenReplaces(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	_, recording := seed(t, store, device)
	validator := recordtest.Speaker()
	givenSpeaker(t, store, device, validator)
	validation := recordtest.Validation(recording.ID, validator.Speaker)

	result, err := store.PutValidation(context.Background(), device, validation)
	expectResult(t, result, err, Stored)

	result, err = store.PutValidation(context.Background(), device, validation)
	expectResult(t, result, err, Unchanged)

	correction := "A made-up correction"
	validation.Verdict, validation.CorrectedText = "bad", &correction
	result, err = store.PutValidation(context.Background(), device, validation)
	expectResult(t, result, err, Stored)
}

func TestPutValidationKeepsItsFirstPosition(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	_, recording := seed(t, store, device)
	first, second := recordtest.Speaker(), recordtest.Speaker()
	givenSpeaker(t, store, device, first)
	givenSpeaker(t, store, device, second)
	givenValidation(t, store, device, recordtest.Validation(recording.ID, first.Speaker))
	givenValidation(t, store, device, recordtest.Validation(recording.ID, second.Speaker))

	changed := recordtest.Validation(recording.ID, first.Speaker)
	changed.Verdict = "bad"
	givenValidation(t, store, device, changed)

	firstPosition := count(t, store, "SELECT position FROM validations WHERE validator = ?", first.Speaker)
	secondPosition := count(t, store, "SELECT position FROM validations WHERE validator = ?", second.Speaker)
	if firstPosition >= secondPosition {
		t.Errorf("positions = %d, %d; want the first upload first", firstPosition, secondPosition)
	}
}

func TestPutValidationNeedsAKnownRecording(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	validator := recordtest.Speaker()
	givenSpeaker(t, store, device, validator)

	_, err := store.PutValidation(context.Background(), device, recordtest.Validation(recordtest.RecordingID(), validator.Speaker))

	expectError(t, err, ErrRecordingUnknown)
}

func TestPutValidationNeedsAKnownValidator(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	_, recording := seed(t, store, device)

	_, err := store.PutValidation(context.Background(), device, recordtest.Validation(recording.ID, recordtest.SpeakerID()))

	expectError(t, err, ErrSpeakerUnknown)
}

func TestPutValidationByAWithdrawnValidatorIsRefused(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	_, recording := seed(t, store, device)
	validator := recordtest.Speaker()
	givenSpeaker(t, store, device, validator)
	givenSpeaker(t, store, device, recordtest.Withdrawal(validator))

	_, err := store.PutValidation(context.Background(), device, recordtest.Validation(recording.ID, validator.Speaker))

	expectError(t, err, ErrSpeakerWithdrawn)
}

func TestPutValidationOfOwnRecordingIsRefused(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	speaker, recording := seed(t, store, device)

	_, err := store.PutValidation(context.Background(), device, recordtest.Validation(recording.ID, speaker.Speaker))

	expectRecordError(t, err, record.CodeConsentRefused, "validator")
}

func TestPutValidationNeedsTheTrainingScope(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	speaker, recording := seed(t, store, device)
	speaker.Scopes = []string{"phrasebook", "share"}
	givenSpeaker(t, store, device, speaker)
	validator := recordtest.Speaker()
	givenSpeaker(t, store, device, validator)

	_, err := store.PutValidation(context.Background(), device, recordtest.Validation(recording.ID, validator.Speaker))

	expectRecordError(t, err, record.CodeConsentRefused, "recording")
}

func TestPutValidationFromAnotherDeviceIsRefused(t *testing.T) {
	store := openStore(t)
	owner := createDevice(t, store, "Phone 1")
	other := createDevice(t, store, "Phone 2")
	_, recording := seed(t, store, owner)
	validator := recordtest.Speaker()
	givenSpeaker(t, store, other, validator)

	_, err := store.PutValidation(context.Background(), other, recordtest.Validation(recording.ID, validator.Speaker))

	expectError(t, err, ErrOwnedElsewhere)
}

func TestPutValidationByAnotherDevicesValidatorIsRefused(t *testing.T) {
	store := openStore(t)
	owner := createDevice(t, store, "Phone 1")
	other := createDevice(t, store, "Phone 2")
	_, recording := seed(t, store, owner)
	validator := recordtest.Speaker()
	givenSpeaker(t, store, other, validator)

	_, err := store.PutValidation(context.Background(), owner, recordtest.Validation(recording.ID, validator.Speaker))

	expectError(t, err, ErrOwnedElsewhere)
}

func TestWithdrawalRemovesRowsAndValidationsInBothDirections(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	withdrawing, withdrawnRecording := seed(t, store, device)
	staying, stayingRecording := seed(t, store, device)
	givenValidation(t, store, device, recordtest.Validation(withdrawnRecording.ID, staying.Speaker))
	givenValidation(t, store, device, recordtest.Validation(stayingRecording.ID, withdrawing.Speaker))

	result, err := store.PutSpeaker(context.Background(), device, recordtest.Withdrawal(withdrawing), today)

	expectResult(t, result, err, Withdrawn)
	if remaining := count(t, store, "SELECT count(*) FROM speakers WHERE speaker = ?", withdrawing.Speaker); remaining != 0 {
		t.Errorf("speaker rows = %d, want 0", remaining)
	}
	if remaining := count(t, store, "SELECT count(*) FROM recordings WHERE speaker = ?", withdrawing.Speaker); remaining != 0 {
		t.Errorf("recordings = %d, want 0", remaining)
	}
	if remaining := count(t, store, "SELECT count(*) FROM validations"); remaining != 0 {
		t.Errorf("validations = %d, want 0", remaining)
	}
	if remaining := count(t, store, "SELECT count(*) FROM recordings WHERE speaker = ?", staying.Speaker); remaining != 1 {
		t.Errorf("other speaker's recordings = %d, want 1", remaining)
	}
}

func TestWithdrawalQueuesTheSpeakersAudio(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	speaker, recording := seed(t, store, device)

	givenSpeaker(t, store, device, recordtest.Withdrawal(speaker))

	deletions, err := store.BlobDeletions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{recording.Audio, "consent/" + speaker.Speaker + ".wav"}
	slices.Sort(want)
	if !slices.Equal(deletions, want) {
		t.Errorf("deletions = %v, want %v", deletions, want)
	}
}

func TestWithdrawalLeavesATombstoneWithDaysOnly(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	speaker, _ := seed(t, store, device)

	givenSpeaker(t, store, device, recordtest.Withdrawal(speaker))

	tombstones := count(t, store, "SELECT count(*) FROM tombstones WHERE speaker = ? AND variety = 'kyu' AND consented_on = '2026-12-01' AND withdrawn_on = '2026-12-15'", speaker.Speaker)
	if tombstones != 1 {
		t.Errorf("tombstones = %d, want 1", tombstones)
	}
	withdrawn, err := store.WithdrawnSpeakers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(withdrawn, []string{speaker.Speaker}) {
		t.Errorf("withdrawn = %v, want the speaker", withdrawn)
	}
}

func TestWithdrawalIsRepeatable(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	speaker, _ := seed(t, store, device)
	givenSpeaker(t, store, device, recordtest.Withdrawal(speaker))

	result, err := store.PutSpeaker(context.Background(), device, recordtest.Withdrawal(speaker), today)

	expectResult(t, result, err, Withdrawn)
}

func TestWithdrawalOfAnUnknownSpeakerLeavesATombstone(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	speaker := recordtest.Speaker()

	result, err := store.PutSpeaker(context.Background(), device, recordtest.Withdrawal(speaker), today)

	expectResult(t, result, err, Withdrawn)
	_, err = store.PutSpeaker(context.Background(), device, speaker, today)
	expectError(t, err, ErrSpeakerWithdrawn)
}

func TestReuploadAfterTheTombstoneIsRefused(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	speaker, recording := seed(t, store, device)
	givenSpeaker(t, store, device, recordtest.Withdrawal(speaker))

	_, err := store.PutSpeaker(context.Background(), device, speaker, today)
	expectError(t, err, ErrSpeakerWithdrawn)

	_, err = store.PutRecording(context.Background(), device, recording)
	expectError(t, err, ErrSpeakerWithdrawn)
}

func TestWithdrawalFromAnotherDeviceIsRefused(t *testing.T) {
	store := openStore(t)
	owner := createDevice(t, store, "Phone 1")
	other := createDevice(t, store, "Phone 2")
	speaker, _ := seed(t, store, owner)

	_, err := store.PutSpeaker(context.Background(), other, recordtest.Withdrawal(speaker), today)

	expectError(t, err, ErrOwnedElsewhere)
	if remaining := count(t, store, "SELECT count(*) FROM recordings WHERE speaker = ?", speaker.Speaker); remaining != 1 {
		t.Errorf("recordings = %d, want 1", remaining)
	}
}

// A speaker id that collides with another device's withdrawn speaker must not withdraw this device's speaker.
func TestAnotherDevicesTombstoneIsOwnedElsewhere(t *testing.T) {
	store := openStore(t)
	owner := createDevice(t, store, "Phone 1")
	other := createDevice(t, store, "Phone 2")
	speaker, recording := seed(t, store, owner)
	givenSpeaker(t, store, owner, recordtest.Withdrawal(speaker))

	_, err := store.PutSpeaker(context.Background(), other, speaker, today)
	expectError(t, err, ErrOwnedElsewhere)

	_, err = store.PutSpeaker(context.Background(), other, recordtest.Withdrawal(speaker), today)
	expectError(t, err, ErrOwnedElsewhere)

	_, err = store.PutRecording(context.Background(), other, recording)
	expectError(t, err, ErrOwnedElsewhere)
}

func TestListedBlobsAreTheRowsAudioAndSpokenConsent(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	speaker, recording := seed(t, store, device)
	silent := recordtest.Speaker()
	silent.ConsentAudio = nil
	givenSpeaker(t, store, device, silent)

	listed, err := store.ListedBlobs(context.Background())

	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{recording.Audio: true, *speaker.ConsentAudio: true}
	if len(listed) != len(want) {
		t.Fatalf("listed = %v, want %v", listed, want)
	}
	for key := range want {
		if !listed[key] {
			t.Errorf("listed = %v, want %s", listed, key)
		}
	}
}

func TestForgetBlobDeletion(t *testing.T) {
	store := openStore(t)
	device := createDevice(t, store, "Phone 1")
	speaker, recording := seed(t, store, device)
	givenSpeaker(t, store, device, recordtest.Withdrawal(speaker))

	if err := store.ForgetBlobDeletion(context.Background(), recording.Audio); err != nil {
		t.Fatal(err)
	}

	deletions, err := store.BlobDeletions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(deletions, []string{"consent/" + speaker.Speaker + ".wav"}) {
		t.Errorf("deletions = %v, want only the spoken consent", deletions)
	}
}
