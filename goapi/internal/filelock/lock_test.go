package filelock

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestLockWaitsForItsHolder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	unlock, err := Lock(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := TryLock(path); err == nil {
		t.Fatal("TryLock took a lock that is held")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := Lock(ctx, path); !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), path) {
		t.Fatalf("Lock on a held file: %v, want a deadline error that names %s", err, path)
	}

	released := make(chan struct{})
	got := make(chan error)
	go func() {
		unlock, err := Lock(context.Background(), path)
		select {
		case <-released:
		default:
			err = errors.New("Lock returned before the holder let go")
		}
		if unlock != nil {
			unlock()
		}
		got <- err
	}()
	time.Sleep(50 * time.Millisecond)
	close(released)
	unlock()
	if err := <-got; err != nil {
		t.Fatal(err)
	}
}

// Another user of the cache opens the lock file read-only, whatever the umask
// was of the one who made it.
func TestLockFileIsReadableByAll(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no umask")
	}
	path := filepath.Join(t.TempDir(), "x.lock")
	if err := os.WriteFile(path, nil, 0o600); err != nil { // what a umask of 077 leaves
		t.Fatal(err)
	}
	unlock, err := Lock(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o644 {
		t.Errorf("lock file %v (%v), want mode 644", st.Mode(), err)
	}
}
