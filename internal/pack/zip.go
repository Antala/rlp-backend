package pack

import (
	"archive/zip"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
)

const (
	// A pack at both limits still unzips.
	unzipLimit = ManifestLimit + FilesLimit
	entryLimit = 4096
)

// Refusal is why Unzip refused a zip. It never names an entry, which may be anything zipped by mistake.
type Refusal string

func (refusal Refusal) Error() string {
	return string(refusal)
}

// Unzip writes the zip's files and directories into destination, an empty directory, and refuses a zip that is
// unsafe or too large to be a pack. A refused zip may leave part of itself in destination.
func Unzip(reader io.ReaderAt, size int64, destination string) error {
	archive, err := zip.NewReader(reader, size)
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		return Refusal("the upload is not a zip file")
	}
	if len(archive.File) > entryLimit {
		return Refusal("the zip holds more than 4096 entries")
	}
	root, err := os.OpenRoot(destination)
	if err != nil {
		return err
	}
	defer root.Close()

	remaining := int64(unzipLimit)
	for _, entry := range archive.File {
		name := strings.TrimSuffix(entry.Name, "/")
		if !isPlainPath(name) {
			return Refusal("the zip holds a path that is not plain and relative")
		}
		mode := entry.Mode()
		switch {
		case mode.IsDir():
			if err := root.MkdirAll(name, 0o755); err != nil {
				return err
			}
		case mode.IsRegular():
			written, err := unzipFile(root, name, entry, remaining)
			if err != nil {
				return err
			}
			remaining -= written
		default:
			return Refusal("the zip holds a link or a special file")
		}
	}
	return nil
}

// isPlainPath reports whether name is a relative path that stays where it is put.
func isPlainPath(name string) bool {
	return fs.ValidPath(name) && name != "." && !strings.Contains(name, `\`) && path.Clean(name) == name
}

func unzipFile(root *os.Root, name string, entry *zip.File, remaining int64) (int64, error) {
	if directory := path.Dir(name); directory != "." {
		if err := root.MkdirAll(directory, 0o755); err != nil {
			return 0, err
		}
	}
	output, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return 0, Refusal("the zip holds the same path twice")
	}
	if err != nil {
		return 0, err
	}
	defer output.Close()
	input, err := entry.Open()
	if err != nil {
		return 0, Refusal("the zip is damaged")
	}
	defer input.Close()
	written, err := io.Copy(output, io.LimitReader(input, remaining+1))
	if errors.Is(err, zip.ErrChecksum) || errors.Is(err, zip.ErrFormat) || errors.Is(err, io.ErrUnexpectedEOF) {
		return 0, Refusal("the zip is damaged")
	}
	if err != nil {
		return 0, err
	}
	if written > remaining {
		return 0, Refusal("the zip unpacks to more than 66 MiB")
	}
	return written, output.Close()
}
