// Package lock keeps a file held by one holder at a time, across processes.
package lock

import (
	"errors"
	"io"
	"os"
	"syscall"
)

// ErrHeld is a lock that something else holds.
var ErrHeld = errors.New("lock: held elsewhere")

// Take holds the lock on the file at path, creating the file if need be, until the returned closer is closed or the process exits.
// It fails at once with ErrHeld while anything else holds it, in this process or another.
func Take(path string) (io.Closer, error) {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	// flock, unlike fcntl, locks per open file, so two holders in one process exclude each other too.
	err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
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
