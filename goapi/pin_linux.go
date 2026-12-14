package camoufox

import (
	"os/exec"
	"runtime"

	"golang.org/x/sys/unix"
)

// startPinned starts cmd on count of the usable cores (0: all), unpinned if the
// pin fails, as cpu_affinity.pin does. Only the locked forking thread takes the
// mask: the runtime clones new threads from its template thread (runtime.newm).
func startPinned(cmd *exec.Cmd, count int) error {
	runtime.LockOSThread()
	var before, pinned unix.CPUSet
	if count > 0 && unix.SchedGetaffinity(0, &before) == nil && count < before.Count() {
		for _, c := range pickCores(coresOf(&before), count) {
			pinned.Set(c)
		}
		if unix.SchedSetaffinity(0, &pinned) == nil {
			defer func() {
				// A thread left on the mask stays locked, so no other goroutine runs on it.
				if unix.SchedSetaffinity(0, &before) == nil {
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
