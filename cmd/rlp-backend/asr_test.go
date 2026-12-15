package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Antala/rlp-backend/internal/record"
	"github.com/Antala/rlp-backend/internal/recordtest"
	"github.com/Antala/rlp-backend/internal/wavtest"
)

// phone uploads to a running server as rlp-app would.
type phone struct {
	t     *testing.T
	base  string
	token string
}

func (p phone) put(path, contentType string, body []byte, headers map[string]string) int {
	p.t.Helper()
	request, err := http.NewRequest(http.MethodPut, p.base+path, bytes.NewReader(body))
	if err != nil {
		p.t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+p.token)
	request.Header.Set("Content-Type", contentType)
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		p.t.Fatal(err)
	}
	defer response.Body.Close()
	io.Copy(io.Discard, response.Body)
	return response.StatusCode
}

func (p phone) putRow(path string, row any, want int) {
	p.t.Helper()
	body, err := json.Marshal(row)
	if err != nil {
		p.t.Fatal(err)
	}
	if status := p.put(path, "application/json", body, nil); status != want {
		p.t.Fatalf("PUT %s: status %d, want %d", path, status, want)
	}
}

func (p phone) putAudio(path string, audio []byte) {
	p.t.Helper()
	sum := sha256.Sum256(audio)
	if status := p.put(path, "audio/wav", audio, map[string]string{"Content-SHA256": hex.EncodeToString(sum[:])}); status != http.StatusCreated {
		p.t.Fatalf("PUT %s: status %d, want 201", path, status)
	}
}

func (p phone) speaker(scopes ...string) record.Speaker {
	p.t.Helper()
	speaker := recordtest.Speaker()
	speaker.Scopes = scopes
	p.putRow("/v1/speakers/"+speaker.Speaker, speaker, http.StatusOK)
	p.putAudio("/v1/speakers/"+speaker.Speaker+"/consent-audio", wavtest.Sine(3))
	return speaker
}

func (p phone) recordings(speaker record.Speaker, count int) []record.Recording {
	p.t.Helper()
	var recordings []record.Recording
	for range count {
		recording := recordtest.Recording(speaker.Speaker)
		p.putRow("/v1/recordings/"+recording.ID, recording, http.StatusOK)
		p.putAudio("/v1/recordings/"+recording.ID+"/audio", wavtest.Sine(recording.DurationSeconds))
		recordings = append(recordings, recording)
	}
	return recordings
}

func (p phone) validate(recording record.Recording, validator record.Speaker, correction *string) {
	p.t.Helper()
	verdict := "ok"
	if correction != nil {
		verdict = "bad"
	}
	validation := record.Validation{Recording: recording.ID, Validator: validator.Speaker, Verdict: verdict, CorrectedText: correction}
	p.putRow("/v1/validations/"+recording.ID+"/"+validator.Speaker, validation, http.StatusOK)
}

func joinServer(t *testing.T, env environment, base string) phone {
	t.Helper()
	join := enrolDevice(t, env)
	response, err := http.Post(base+"/v1/enrolments/redeem", "application/json", strings.NewReader(fmt.Sprintf(`{"code":%q}`, join.Code)))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var redeemed struct {
		DeviceToken string `json:"device_token"`
	}
	if err := json.NewDecoder(response.Body).Decode(&redeemed); err != nil || response.StatusCode != http.StatusCreated {
		t.Fatalf("redeem: status %d", response.StatusCode)
	}
	return phone{t: t, base: base, token: redeemed.DeviceToken}
}

// TestSnapshotImportsIntoRlpAsr runs only from make test-asr, which sets RLP_ASR to an rlp-asr checkout.
func TestSnapshotImportsIntoRlpAsr(t *testing.T) {
	project := os.Getenv("RLP_ASR")
	if project == "" {
		t.Skip("RLP_ASR is not set; run make test-asr")
	}
	env := newEnvironment(t)
	phone := joinServer(t, env, startServe(t, env))

	trained := phone.speaker("phrasebook", "training")
	withdrawing := phone.speaker("training", "share")
	phrasebookOnly := phone.speaker("phrasebook")
	checker := phone.speaker("training")
	trainedRecordings := phone.recordings(trained, 3)
	phone.recordings(withdrawing, 2)
	phone.recordings(phrasebookOnly, 2)
	phone.recordings(checker, 1)
	unsent := recordtest.Recording(trained.Speaker)
	phone.putRow("/v1/recordings/"+unsent.ID, unsent, http.StatusOK)
	correction := "A made-up correction"
	phone.validate(trainedRecordings[0], checker, nil)
	phone.validate(trainedRecordings[1], checker, &correction)
	phone.validate(trainedRecordings[2], withdrawing, nil)
	phone.putRow("/v1/speakers/"+withdrawing.Speaker, recordtest.Withdrawal(withdrawing), http.StatusOK)

	directory := t.TempDir()
	snapshotPath := filepath.Join(directory, "snapshot.zip")
	if status, _, errorOutput := runCommand(t, env, "snapshot", "--out", snapshotPath); status != 0 {
		t.Fatalf("snapshot: status %d: %s", status, errorOutput)
	}
	expectOnlyTheWithdrawalRow(t, snapshotPath, withdrawing.Speaker)

	dataset := filepath.Join(directory, "dataset")
	command := exec.Command("uv", "run", "--project", project, "rlp-asr", "import-export", snapshotPath, dataset)
	// Keep uv's virtual environment out of the rlp-asr checkout.
	command.Env = append(os.Environ(), "UV_PROJECT_ENVIRONMENT="+filepath.Join(directory, "venv"))
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("rlp-asr import-export: %v\n%s", err, output)
	}
	t.Logf("rlp-asr import-export:\n%s", output)

	for _, want := range []string{"kept 4 recording(s)", "excluded 2: no_training_scope"} {
		if !strings.Contains(string(output), want) {
			t.Errorf("output lacks %q", want)
		}
	}
	if strings.Count(string(output), "excluded") != 1 {
		t.Error("rlp-asr excluded something besides the no-training speaker's recordings")
	}
	metadata, err := os.ReadFile(filepath.Join(dataset, "metadata.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(metadata), withdrawing.Speaker) || strings.Contains(string(metadata), phrasebookOnly.Speaker) {
		t.Error("the dataset holds the withdrawn or no-training speaker")
	}
	if !strings.Contains(string(metadata), correction) {
		t.Error("the dataset lacks the correction")
	}
}

// expectOnlyTheWithdrawalRow checks that the snapshot names the withdrawn speaker once, in a withdrawn row.
func expectOnlyTheWithdrawalRow(t *testing.T, path, speaker string) {
	t.Helper()
	archive, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	mentions := 0
	for _, member := range archive.File {
		if strings.Contains(member.Name, speaker) {
			t.Errorf("member %s belongs to the withdrawn speaker", member.Name)
		}
		reader, err := member.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(reader)
		reader.Close()
		if err != nil {
			t.Fatal(err)
		}
		for line := range strings.SplitSeq(string(content), "\n") {
			if !strings.Contains(line, speaker) {
				continue
			}
			mentions++
			if member.Name != "speakers.jsonl" || !strings.Contains(line, `"withdrawn":true`) {
				t.Errorf("%s names the withdrawn speaker: %s", member.Name, line)
			}
		}
	}
	if mentions != 1 {
		t.Errorf("the withdrawn speaker is named %d times, want once", mentions)
	}
}
