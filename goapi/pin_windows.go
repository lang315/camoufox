package camoufox

import (
	"errors"
	"fmt"
	"math/bits"
	"syscall"
	"unsafe"
)

var (
	procGetProcessAffinityMask = modkernel32.NewProc("GetProcessAffinityMask")
	procSetProcessAffinityMask = modkernel32.NewProc("SetProcessAffinityMask")
)

// pinProcess restricts h to count of its cores. A process inherits its parent's
// affinity, so whatever h starts runs on them too. A pin that fails leaves h
// unpinned with a warning, as cpu_affinity.pin_driver does.
func pinProcess(h syscall.Handle, count int) {
	before := processMask(h)
	if before == 0 {
		warnUnpinned(count, errors.New("the affinity mask of the process could not be read"))
		return
	}
	if count >= bits.OnesCount(uint(before)) {
		return
	}
	var mask uintptr
	for _, c := range pickCores(coresOfMask(before), count) {
		mask |= 1 << c
	}
	if ok, _, err := procSetProcessAffinityMask.Call(uintptr(h), mask); ok == 0 {
		warnUnpinned(count, fmt.Errorf("Windows refused the affinity mask: %w", err))
	}
}

// processMask is the cores h may run on, one bit each, or 0 if unreadable.
func processMask(h syscall.Handle) uintptr {
	var process, system uintptr
	if ok, _, _ := procGetProcessAffinityMask.Call(uintptr(h),
		uintptr(unsafe.Pointer(&process)), uintptr(unsafe.Pointer(&system))); ok == 0 {
		return 0
	}
	return process
}

// coresOfMask lists the cores of mask, in order.
func coresOfMask(mask uintptr) []int {
	var cores []int
	for c := range bits.Len(uint(mask)) {
		if mask&(1<<c) != 0 {
			cores = append(cores, c)
		}
	}
	return cores
}
