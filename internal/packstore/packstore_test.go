package packstore

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/Antala/rlp-backend/internal/packtest"
)

func open(t *testing.T, directory string) *Store {
	t.Helper()
	store, problems, err := Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) > 0 {
		t.Fatalf("the live pack fails its check: %v", problems)
	}
	return store
}

func expectLive(t *testing.T, store *Store, version string) *Live {
	t.Helper()
	live := store.Current()
	if live == nil {
		t.Fatalf("no pack is live, want version %s", version)
	}
	if live.Pack.Version != version {
		t.Fatalf("version %s is live, want %s", live.Pack.Version, version)
	}
	return live
}

func versionOf(version string) packtest.Pack {
	pack := packtest.Valid()
	pack.Manifest["version"] = version
	return pack
}

func TestPackstoreHoldsNothingAtFirst(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "pack"))

	if live := store.Current(); live != nil {
		t.Errorf("live = %+v, want none", live)
	}
}

func TestPackstorePublishMakesAPackLive(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "pack"))
	pack := versionOf("v1")

	published, err := store.Publish(pack.Directory(t))

	if err != nil {
		t.Fatal(err)
	}
	if published.ID != "made-up" || published.Version != "v1" {
		t.Errorf("published %+v", published)
	}
	live := expectLive(t, store, "v1")
	content, err := os.ReadFile(filepath.Join(live.Directory, "pictures", "door.jpg"))
	if err != nil || string(content) != string(pack.Files["pictures/door.jpg"]) {
		t.Errorf("door.jpg = %q, %v", content, err)
	}
	if !live.Serves("pack.json") || !live.Serves("pictures/door.jpg") || live.Serves("pictures/other.jpg") || live.Serves("../pack.json") {
		t.Error("Serves answers wrongly")
	}
}

func TestPackstorePublishReplacesTheLivePackAndDeletesTheOld(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "pack")
	store := open(t, directory)
	if _, err := store.Publish(versionOf("v1").Directory(t)); err != nil {
		t.Fatal(err)
	}
	old := store.Current().Directory

	if _, err := store.Publish(versionOf("v2").Directory(t)); err != nil {
		t.Fatal(err)
	}

	expectLive(t, store, "v2")
	if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the old version is still there: %v", err)
	}
	versions, _ := os.ReadDir(filepath.Join(directory, "versions"))
	if len(versions) != 1 {
		t.Errorf("versions = %v, want one", versions)
	}
}

func TestPackstoreAFailedPublishLeavesTheOldPackLive(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "pack")
	store := open(t, directory)
	if _, err := store.Publish(versionOf("v1").Directory(t)); err != nil {
		t.Fatal(err)
	}
	broken := versionOf("v2")
	source := broken.Directory(t)
	if err := os.Remove(filepath.Join(source, "pictures", "door.jpg")); err != nil {
		t.Fatal(err)
	}

	_, err := store.Publish(source)

	var invalid *InvalidError
	if !errors.As(err, &invalid) || len(invalid.Problems) == 0 {
		t.Fatalf("error %v, want the problems", err)
	}
	expectLive(t, store, "v1")
	if reopened := open(t, directory); reopened.Current().Pack.Version != "v1" {
		t.Error("after a restart, v1 is not live")
	}
	versions, _ := os.ReadDir(filepath.Join(directory, "versions"))
	if len(versions) != 1 {
		t.Errorf("versions = %v, want only v1's", versions)
	}
}

func TestPackstoreARestartServesThePublishedPack(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "pack")
	if _, err := open(t, directory).Publish(versionOf("v1").Directory(t)); err != nil {
		t.Fatal(err)
	}

	expectLive(t, open(t, directory), "v1")
}

func TestPackstoreARestartClearsWhatAnInterruptedPublishLeft(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "pack")
	store := open(t, directory)
	if _, err := store.Publish(versionOf("v1").Directory(t)); err != nil {
		t.Fatal(err)
	}
	staging, err := store.Staging()
	if err != nil {
		t.Fatal(err)
	}
	versionOf("v2").Write(t, staging)
	versionOf("v3").Write(t, filepath.Join(directory, "versions", "interrupted"))

	reopened := open(t, directory)

	expectLive(t, reopened, "v1")
	if _, err := os.Stat(staging); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("staging survived: %v", err)
	}
	if _, err := os.Stat(filepath.Join(directory, "versions", "interrupted")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the interrupted version survived: %v", err)
	}
}

func TestPackstoreOpenServesNoPackWhenTheLiveOneFailsItsCheck(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "pack")
	store := open(t, directory)
	if _, err := store.Publish(versionOf("v1").Directory(t)); err != nil {
		t.Fatal(err)
	}
	damaged := filepath.Join(store.Current().Directory, "pictures", "door.jpg")
	if err := os.WriteFile(damaged, []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}

	reopened, problems, err := Open(directory)

	if err != nil {
		t.Fatal(err)
	}
	if len(problems) == 0 {
		t.Error("no problems, want the damaged file's")
	}
	if live := reopened.Current(); live != nil {
		t.Errorf("version %s is live, want none", live.Pack.Version)
	}
	if _, err := os.Stat(damaged); err != nil {
		t.Errorf("the damaged pack was not kept: %v", err)
	}
	if _, err := reopened.Publish(versionOf("v2").Directory(t)); err != nil {
		t.Fatal(err)
	}
	expectLive(t, reopened, "v2")
}

func TestPackstoreCurrentDuringPublish(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "pack"))
	sources := []string{versionOf("v1").Directory(t), versionOf("v2").Directory(t)}
	var readers sync.WaitGroup
	done := make(chan struct{})
	for range 4 {
		readers.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
				}
				if live := store.Current(); live != nil && live.Pack.Version != "v1" && live.Pack.Version != "v2" {
					t.Errorf("version %q", live.Pack.Version)
				}
			}
		})
	}

	for index := range 6 {
		if _, err := store.Publish(sources[index%2]); err != nil {
			t.Error(err)
		}
	}
	close(done)
	readers.Wait()
}
