package camoufox

import (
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
	pinByMask(count, processMask(h), func(mask uintptr) error {
		if ok, _, err := procSetProcessAffinityMask.Call(uintptr(h), mask); ok == 0 {
			return err
		}
		return nil
	})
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
