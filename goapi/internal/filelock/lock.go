// Package filelock holds an exclusive lock on a file, which the OS drops when
// the process that holds it ends.
package filelock

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"
)

// TryLock takes the lock on path, or fails at once when another holds it.
func TryLock(path string) (unlock func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := tryLock(f); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

// Lock takes the lock on path, waiting for its holder until ctx ends. The error
// is errors.ErrUnsupported when the filesystem has no locks.
func Lock(ctx context.Context, path string) (unlock func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if errors.Is(err, fs.ErrPermission) {
		// Another user's lock file: reading it is enough to lock it.
		if r, readErr := os.Open(path); readErr == nil {
			f, err = r, nil
		}
	}
	if err != nil {
		return nil, err
	}
	// The umask can hide a new file from the other users of the folder. Only its
	// owner can change the mode, so an error here is another user's file.
	_ = f.Chmod(0o644)
	for {
		err := tryLock(f)
		if err == nil {
			return func() { f.Close() }, nil
		}
		if !held(err) {
			f.Close()
			if unsupported(err) {
				err = errors.ErrUnsupported
			}
			return nil, fmt.Errorf("lock %s: %w", path, err)
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, fmt.Errorf("lock %s: another process holds it: %w", path, ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
}
