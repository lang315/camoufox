package camoufox

import (
	"os/exec"
	"runtime"

	"golang.org/x/sys/unix"
)

// startPinned starts cmd on count of the cores it may use (0: all of them). A
// child inherits the mask of the thread that forks it, so this thread takes the
// mask for the length of the start. No other goroutine runs on a locked thread,
// and a thread the runtime needs meanwhile is cloned from its template thread,
// not from this one (runtime.newm and LockOSThread, proc.go), so the mask stays
// here.
//
// A pin that fails starts cmd unpinned, as cpu_affinity.pin does.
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
