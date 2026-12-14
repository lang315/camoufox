package camoufox

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ProcessCores is the cores the process pid may run on, in order.
func ProcessCores(pid int) ([]int, error) {
	h, err := syscall.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return nil, err
	}
	defer syscall.CloseHandle(h)
	mask := processMask(h)
	if mask == 0 {
		return nil, fmt.Errorf("no affinity mask for process %d", pid)
	}
	return coresOfMask(mask), nil
}

// ThreadCores is the cores this process may run on: its threads have no mask of
// their own to inherit.
func ThreadCores() ([][]int, error) {
	cores, err := ProcessCores(os.Getpid())
	return [][]int{cores}, err
}

// BrowserPID is the process Launch started for b.
func BrowserPID(b *Browser) int { return b.proc.(*winProc).pid }

// Descendants is every process below pid.
func Descendants(pid int) ([]int, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snapshot)
	parents := map[int]int{}
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		parents[int(entry.ProcessID)] = int(entry.ParentProcessID)
	}
	if err != windows.ERROR_NO_MORE_FILES {
		return nil, err
	}
	// A "child" older than its parent only has the ID of a dead parent, reused.
	for child, parent := range parents {
		c, childErr := started(child)
		p, parentErr := started(parent)
		if childErr == nil && parentErr == nil && c < p {
			delete(parents, child)
		}
	}
	return below(pid, parents), nil
}

// started is when the process pid was created.
func started(pid int) (int64, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(h)
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return 0, err
	}
	return created.Nanoseconds(), nil
}
