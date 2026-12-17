package main

import (
	"fmt"
	"io"
	"os"

	"github.com/Antala/rlp-backend/internal/pack"
)

func packCommand(arguments []string, output io.Writer) error {
	if len(arguments) != 2 || arguments[0] != "check" {
		return fmt.Errorf("%w: pack check takes one directory or zip", errUsage)
	}
	return checkPack(arguments[1], output)
}

// checkPack prints the pack's id, version and file count, or each of its problems on a line of its own.
func checkPack(path string, output io.Writer) error {
	directory, cleanUp, err := packDirectory(path)
	if err != nil {
		return err
	}
	defer cleanUp()

	checked, problems := pack.Check(os.DirFS(directory))
	for _, problem := range problems {
		if _, err := fmt.Fprintln(output, problem); err != nil {
			return err
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("%s is not a valid pack: %d problems", path, len(problems))
	}
	_, err = fmt.Fprintf(output, "ok %s %s, %d files\n", checked.ID, checked.Version, len(checked.Files))
	return err
}

// packDirectory is path itself when it is a directory, or a temporary directory holding the zip it names.
func packDirectory(path string) (string, func(), error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", nil, err
	}
	if info.IsDir() {
		return path, func() {}, nil
	}
	archive, err := os.Open(path)
	if err != nil {
		return "", nil, err
	}
	defer archive.Close()
	directory, err := os.MkdirTemp("", "rlp-pack-")
	if err != nil {
		return "", nil, err
	}
	cleanUp := func() { os.RemoveAll(directory) }
	if err := pack.Unzip(archive, info.Size(), directory); err != nil {
		cleanUp()
		return "", nil, err
	}
	return directory, cleanUp, nil
}
