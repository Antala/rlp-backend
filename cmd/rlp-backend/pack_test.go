package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Antala/rlp-backend/internal/packstore"
	"github.com/Antala/rlp-backend/internal/packtest"
)

func TestPackCheckAcceptsAGoodDirectoryAndZip(t *testing.T) {
	pack := packtest.Valid()
	archive := filepath.Join(t.TempDir(), "made-up.zip")
	if err := os.WriteFile(archive, pack.Zip(t), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{"directory": pack.Directory(t), "zip": archive} {
		t.Run(name, func(t *testing.T) {
			status, output, errorOutput := runCommand(t, environment{}, "pack", "check", path)

			if status != 0 || output != "ok made-up 2026-12-17, 4 files\n" {
				t.Errorf("status %d, output %q, error %q", status, output, errorOutput)
			}
		})
	}
}

func TestPackCheckListsEachProblemAndFails(t *testing.T) {
	pack := packtest.Valid()
	delete(pack.Manifest["prompts"].([]any)[0].(map[string]any)["picture"].(map[string]any), "credit")
	pack.Files["pictures/door.jpg"] = []byte("made-up picture byteZ")

	status, output, errorOutput := runCommand(t, environment{}, "pack", "check", pack.Directory(t))

	if status != 1 {
		t.Errorf("status %d, want 1", status)
	}
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if len(lines) != 2 || !strings.Contains(output, "prompts[door].picture.credit") || !strings.Contains(output, "pictures/door.jpg: does not match") {
		t.Errorf("output %q, want one line per problem", output)
	}
	if !strings.Contains(errorOutput, "2 problems") {
		t.Errorf("error %q", errorOutput)
	}
}

func TestPackCheckRefusesAnUnsafeZip(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "unsafe.zip")
	if err := os.WriteFile(archive, packtest.Zip(t, map[string][]byte{"../escape.txt": []byte("x")}), 0o644); err != nil {
		t.Fatal(err)
	}

	status, _, errorOutput := runCommand(t, environment{}, "pack", "check", archive)

	if status != 1 || !strings.Contains(errorOutput, "not plain and relative") {
		t.Errorf("status %d, error %q", status, errorOutput)
	}
}

func TestPackCheckNeedsOnePath(t *testing.T) {
	for _, arguments := range [][]string{{"pack"}, {"pack", "check"}, {"pack", "check", "a", "b"}, {"pack", "publish", "a"}} {
		if status, _, _ := runCommand(t, environment{}, arguments...); status != 2 {
			t.Errorf("%v: status %d, want 2", arguments, status)
		}
	}
}

func TestServeServesThePackPublishedInTheDataDirectory(t *testing.T) {
	empty := newEnvironment(t)
	published := newEnvironment(t)
	packs, _, err := packstore.Open(filepath.Join(published["RLP_DATA"], "pack"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := packs.Publish(packtest.Valid().Directory(t)); err != nil {
		t.Fatal(err)
	}

	if got := status(t, startServe(t, empty)+"/v1/pack/pack.json"); got != http.StatusNotFound {
		t.Errorf("with no pack: status %d, want 404", got)
	}
	if got := status(t, startServe(t, published)+"/v1/pack/pack.json"); got != http.StatusOK {
		t.Errorf("with a pack: status %d, want 200", got)
	}
}

func TestServeServesNoPackButKeepsRunningWhenThePublishedOneFailsItsCheck(t *testing.T) {
	env := newEnvironment(t)
	packs, _, err := packstore.Open(filepath.Join(env["RLP_DATA"], "pack"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := packs.Publish(packtest.Valid().Directory(t)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(packs.Current().Directory, "pictures", "door.jpg"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	env["RLP_ADMIN_LISTEN"] = freeAddress(t)

	base, log := startServeLogging(t, env, freeAddress(t))

	if got := status(t, base+"/v1/pack/pack.json"); got != http.StatusNotFound {
		t.Errorf("pack: status %d, want 404", got)
	}
	if got := status(t, base+"/v1/device"); got != http.StatusUnauthorized {
		t.Errorf("device API: status %d, want 401", got)
	}
	if got := status(t, "http://"+env["RLP_ADMIN_LISTEN"]+"/admin/sign-in"); got != http.StatusOK {
		t.Errorf("dashboard sign-in: status %d, want 200", got)
	}
	lines := strings.Count(log.String(), "language pack")
	if lines != 1 || !strings.Contains(log.String(), "upload it again") {
		t.Errorf("log %q, want one line saying the language pack is not served and to upload it again", log.String())
	}
	if strings.Contains(log.String(), "door.jpg") || strings.Contains(log.String(), env["RLP_DATA"]) {
		t.Errorf("log %q names a path", log.String())
	}
}
