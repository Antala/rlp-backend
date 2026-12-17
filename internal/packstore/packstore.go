// Package packstore keeps the one language pack the server publishes, replacing it whole or not at all.
//
// Its directory holds versions/<random>/, one checked copy of a pack each, and current, a file naming the live one.
package packstore

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Antala/rlp-backend/internal/pack"
)

const (
	currentName  = "current"
	versionsName = "versions"
	stagingName  = "staging"
)

// Live is the published pack. Its files do not change while it is live.
type Live struct {
	Directory string
	Pack      pack.Pack
	served    map[string]bool
}

// Serves reports whether path is pack.json or a file the pack lists.
func (live *Live) Serves(path string) bool {
	return live.served[path]
}

// InvalidError is a pack refused because it failed its check.
type InvalidError struct {
	Problems []pack.Problem
}

func (err *InvalidError) Error() string {
	return fmt.Sprintf("the pack has %d problems", len(err.Problems))
}

type Store struct {
	directory string
	live      atomic.Pointer[Live]
	// publishing keeps one publish at a time.
	publishing sync.Mutex
}

// Open reads the live pack from directory, creating the directory if need be, and deletes whatever an interrupted
// publish or upload left. When the live pack no longer passes its check, problems says why, and the store serves no
// pack until the next publish, keeping the failing one on disk.
func Open(directory string) (store *Store, problems []pack.Problem, err error) {
	if err := os.MkdirAll(filepath.Join(directory, versionsName), 0o700); err != nil {
		return nil, nil, err
	}
	if err := os.RemoveAll(filepath.Join(directory, stagingName)); err != nil {
		return nil, nil, err
	}
	store = &Store{directory: directory}
	name, err := os.ReadFile(filepath.Join(directory, currentName))
	if errors.Is(err, fs.ErrNotExist) {
		return store, nil, store.deleteVersionsExcept("")
	}
	if err != nil {
		return nil, nil, err
	}
	version := filepath.Join(directory, versionsName, filepath.Base(strings.TrimSpace(string(name))))
	live, err := load(version)
	var invalid *InvalidError
	if errors.As(err, &invalid) {
		return store, invalid.Problems, store.deleteVersionsExcept(version)
	}
	if err != nil {
		return nil, nil, err
	}
	store.live.Store(live)
	return store, nil, store.deleteVersionsExcept(live.Directory)
}

// Current is the live pack, or nil when none has been published.
func (store *Store) Current() *Live {
	return store.live.Load()
}

// Staging makes a new empty directory beside the versions, for an upload to be unpacked into before it is published.
// The caller removes it; Open removes any left.
func (store *Store) Staging() (string, error) {
	staging := filepath.Join(store.directory, stagingName)
	if err := os.MkdirAll(staging, 0o700); err != nil {
		return "", err
	}
	return os.MkdirTemp(staging, "upload-")
}

// Publish copies the pack in source into a new version, checks the copy and makes it live, then deletes every other
// version. A pack that fails its check is refused with an *InvalidError, and any failure leaves the live pack as it was.
func (store *Store) Publish(source string) (pack.Pack, error) {
	store.publishing.Lock()
	defer store.publishing.Unlock()

	version := filepath.Join(store.directory, versionsName, randomName())
	live, err := copyVersion(source, version)
	if err != nil {
		os.RemoveAll(version)
		return pack.Pack{}, err
	}
	if err := store.point(filepath.Base(version)); err != nil {
		os.RemoveAll(version)
		return pack.Pack{}, err
	}
	store.live.Store(live)
	// A version left behind is deleted by the next publish or Open, so it does not fail this one.
	store.deleteVersionsExcept(version)
	return live.Pack, nil
}

func copyVersion(source, version string) (*Live, error) {
	checked, problems := pack.Check(os.DirFS(source))
	if len(problems) > 0 {
		return nil, &InvalidError{Problems: problems}
	}
	if err := os.Mkdir(version, 0o700); err != nil {
		return nil, err
	}
	if err := copyFile(source, version, pack.ManifestName); err != nil {
		return nil, err
	}
	for _, file := range checked.Files {
		if err := copyFile(source, version, file.Path); err != nil {
			return nil, err
		}
	}
	return load(version)
}

// load checks the pack in a version, so that only a pack that passes is ever served.
func load(version string) (*Live, error) {
	checked, problems := pack.Check(os.DirFS(version))
	if len(problems) > 0 {
		return nil, &InvalidError{Problems: problems}
	}
	served := map[string]bool{pack.ManifestName: true}
	for _, file := range checked.Files {
		served[file.Path] = true
	}
	return &Live{Directory: version, Pack: checked, served: served}, nil
}

func copyFile(source, destination, path string) error {
	input, err := os.OpenInRoot(source, path)
	if err != nil {
		return err
	}
	defer input.Close()
	target := filepath.Join(destination, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	output, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(output, input); err != nil {
		output.Close()
		return err
	}
	if err := output.Sync(); err != nil {
		output.Close()
		return err
	}
	return output.Close()
}

// point names the live version in current, by writing a new file and renaming it over the old.
func (store *Store) point(name string) error {
	path := filepath.Join(store.directory, currentName)
	temporary := path + ".new"
	if err := os.WriteFile(temporary, []byte(name+"\n"), 0o600); err != nil {
		return err
	}
	file, err := os.Open(temporary)
	if err != nil {
		return err
	}
	err = file.Sync()
	file.Close()
	if err != nil {
		return err
	}
	if err := os.Rename(temporary, path); err != nil {
		return err
	}
	directory, err := os.Open(store.directory)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}

func (store *Store) deleteVersionsExcept(keep string) error {
	versions := filepath.Join(store.directory, versionsName)
	entries, err := os.ReadDir(versions)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if path := filepath.Join(versions, entry.Name()); path != keep {
			if err := os.RemoveAll(path); err != nil {
				return err
			}
		}
	}
	return nil
}

func randomName() string {
	bytes := make([]byte, 8)
	rand.Read(bytes)
	return hex.EncodeToString(bytes)
}
