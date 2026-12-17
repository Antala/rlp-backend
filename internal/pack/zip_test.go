package pack

import (
	"archive/zip"
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Antala/rlp-backend/internal/packtest"
)

func unzip(t *testing.T, archive []byte) (string, error) {
	t.Helper()
	destination := filepath.Join(t.TempDir(), "unzipped")
	if err := os.Mkdir(destination, 0o755); err != nil {
		t.Fatal(err)
	}
	return destination, Unzip(bytes.NewReader(archive), int64(len(archive)), destination)
}

func TestZipUnpacksAPackForCheck(t *testing.T) {
	destination, err := unzip(t, packtest.Valid().Zip(t))
	if err != nil {
		t.Fatal(err)
	}

	checked, problems := Check(os.DirFS(destination))

	if len(problems) != 0 || checked.ID != "made-up" {
		t.Errorf("pack %+v, problems %v", checked, problems)
	}
}

func TestZipRefusesAnUnsafeOrHugeZipWithoutNamingAnEntry(t *testing.T) {
	const secret = "spk-0a0b0c"
	cases := map[string][]byte{
		"parent":     packtest.Zip(t, map[string][]byte{"pack.json": nil, "../" + secret + ".wav": []byte("x")}),
		"nested":     packtest.Zip(t, map[string][]byte{"pack.json": nil, "fonts/../../" + secret + ".wav": []byte("x")}),
		"absolute":   packtest.Zip(t, map[string][]byte{"pack.json": nil, "/tmp/" + secret + ".wav": []byte("x")}),
		"backslash":  packtest.Zip(t, map[string][]byte{"pack.json": nil, `fonts\` + secret + ".wav": []byte("x")}),
		"symlink":    symlinkZip(t, secret),
		"duplicate":  duplicateZip(t, secret),
		"oversize":   packtest.Zip(t, map[string][]byte{secret + ".wav": make([]byte, unzipLimit+1)}),
		"not a zip":  []byte("made-up bytes that are not a zip " + secret),
		"too many":   manyEntriesZip(t),
		"empty name": packtest.Zip(t, map[string][]byte{"": []byte("x")}),
	}
	for name, archive := range cases {
		t.Run(name, func(t *testing.T) {
			destination, err := unzip(t, archive)

			var refusal Refusal
			if !errors.As(err, &refusal) {
				t.Fatalf("error %v, want a refusal", err)
			}
			if strings.Contains(err.Error(), secret) {
				t.Errorf("refusal %q names the entry", err)
			}
			outside, _ := filepath.Glob(filepath.Join(filepath.Dir(destination), "*"))
			if len(outside) != 1 {
				t.Errorf("the zip wrote beside its destination: %v", outside)
			}
		})
	}
}

func symlinkZip(t *testing.T, secret string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	header := &zip.FileHeader{Name: "fonts/" + secret}
	header.SetMode(fs.ModeSymlink | 0o777)
	entry, err := writer.CreateHeader(header)
	if err != nil {
		t.Fatal(err)
	}
	entry.Write([]byte("/etc/passwd"))
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func duplicateZip(t *testing.T, secret string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for range 2 {
		entry, err := writer.Create(secret + ".wav")
		if err != nil {
			t.Fatal(err)
		}
		entry.Write([]byte("x"))
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func manyEntriesZip(t *testing.T) []byte {
	t.Helper()
	entries := map[string][]byte{}
	for index := range entryLimit + 1 {
		entries[strings.Repeat("a", 1+index%8)+"/"+strings.Repeat("b", 1+index/8)] = nil
	}
	return packtest.Zip(t, entries)
}

func TestZipOfAPackWithAnUnlistedFileIsRefusedByCheck(t *testing.T) {
	pack := packtest.Valid()
	pack.Files["recording.wav"] = []byte("made-up audio")
	destination, err := unzip(t, pack.Zip(t))
	if err != nil {
		t.Fatal(err)
	}

	_, problems := Check(os.DirFS(destination))

	if !anyProblemSays(problems, "not listed") {
		t.Errorf("problems %v, want the unlisted file refused", problems)
	}
	for _, problem := range problems {
		if strings.Contains(problem.String(), "recording.wav") {
			t.Errorf("problem %q names the unlisted file", problem)
		}
	}
}

func TestZipKeepsDirectoryEntries(t *testing.T) {
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	if _, err := writer.Create("fonts/"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	destination, err := unzip(t, buffer.Bytes())

	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(destination, "fonts")); err != nil || !info.IsDir() {
		t.Errorf("fonts: %v", err)
	}
}
