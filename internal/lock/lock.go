//go:build unix

// Package lock holds a file against other holders, across processes.
package lock

import (
	"errors"
	"io"
	"os"
	"syscall"
)

// ErrHeld is a lock that something else holds.
var ErrHeld = errors.New("lock: held elsewhere")

// Take holds the file at path alone, creating it if need be, until the returned closer is closed or the process exits.
// It fails at once with ErrHeld while anything else holds it, in this process or another.
func Take(path string) (io.Closer, error) {
	return hold(path, syscall.LOCK_EX)
}

// Share holds the file at path alongside other sharers, creating it if need be, until the returned closer is closed or the process exits.
// It fails at once with ErrHeld while something has taken it.
func Share(path string) (io.Closer, error) {
	return hold(path, syscall.LOCK_SH)
}

func hold(path string, how int) (io.Closer, error) {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	// flock, unlike fcntl, locks per open file, so two holders in one process exclude each other too.
	err = syscall.Flock(int(file.Fd()), how|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		file.Close()
		return nil, ErrHeld
	}
	if err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}
