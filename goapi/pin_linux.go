package camoufox

import (
	"fmt"
	"os/exec"
	"runtime"

	"golang.org/x/sys/unix"
)

// Variables so tests can have the kernel refuse.
var (
	schedGetaffinity = unix.SchedGetaffinity
	schedSetaffinity = unix.SchedSetaffinity
)

// startPinned starts cmd on count of the usable cores (0: all). A pin that fails
// starts it unpinned with a warning, as cpu_affinity.pin_driver does. Only the locked forking thread takes the
// mask: the runtime clones new threads from its template thread (runtime.newm).
func startPinned(cmd *exec.Cmd, count int) error {
	if count <= 0 {
		return cmd.Start()
	}
	runtime.LockOSThread()
	var before, pinned unix.CPUSet
	if err := schedGetaffinity(0, &before); err != nil {
		warnUnpinned(count, fmt.Errorf("the cores of the process could not be read: %w", err))
	} else if count < before.Count() {
		for _, c := range pickCores(coresOf(&before), count) {
			pinned.Set(c)
		}
		if err := schedSetaffinity(0, &pinned); err != nil {
			warnUnpinned(count, fmt.Errorf("the kernel refused the affinity change: %w", err))
		} else {
			defer func() {
				// A thread left on the mask stays locked, so no other goroutine runs on it.
				if schedSetaffinity(0, &before) == nil {
					runtime.UnlockOSThread()
				}
			}()
			return cmd.Start()
		}
	}
	runtime.UnlockOSThread()
	return cmd.Start()
}

// coresOf lists the cores of set, in order.
func coresOf(set *unix.CPUSet) []int {
	var cores []int
	for c := 0; len(cores) < set.Count(); c++ {
		if set.IsSet(c) {
			cores = append(cores, c)
		}
	}
	return cores
}
