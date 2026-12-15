package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSnapshotWritesAnExportZipReadableOnlyByItsOwner(t *testing.T) {
	env := newEnvironment(t)
	out := filepath.Join(t.TempDir(), "snapshot.zip")

	status, _, errorOutput := runCommand(t, env, "snapshot", "--out", out)

	if status != 0 {
		t.Fatalf("status %d: %s", status, errorOutput)
	}
	archive, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	var names []string
	for _, member := range archive.File {
		names = append(names, member.Name)
	}
	if !slices.Equal(names, []string{"manifest.jsonl", "speakers.jsonl", "validations.jsonl"}) {
		t.Errorf("members = %v, want the three JSONL files", names)
	}
	info, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestSnapshotRefusesToReplaceAFile(t *testing.T) {
	env := newEnvironment(t)
	out := filepath.Join(t.TempDir(), "snapshot.zip")
	if err := os.WriteFile(out, []byte("earlier"), 0o600); err != nil {
		t.Fatal(err)
	}

	status, _, _ := runCommand(t, env, "snapshot", "--out", out)

	if status != 1 {
		t.Errorf("status = %d, want 1", status)
	}
	if content, _ := os.ReadFile(out); string(content) != "earlier" {
		t.Error("the file was replaced")
	}
}

func TestSnapshotNeedsOut(t *testing.T) {
	status, _, _ := runCommand(t, newEnvironment(t), "snapshot")

	if status != 2 {
		t.Errorf("status = %d, want 2", status)
	}
}
