package camoufox

import (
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
// unpinned, as cpu_affinity.pin does.
func pinProcess(h syscall.Handle, count int) {
	before := processMask(h)
	if count >= bits.OnesCount(uint(before)) {
		return
	}
	var mask uintptr
	for _, c := range pickCores(coresOfMask(before), count) {
		mask |= 1 << c
	}
	procSetProcessAffinityMask.Call(uintptr(h), mask)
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
