package camoufox

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const processQueryLimitedInformation = 0x1000

// ProcessCores is the cores the process pid may run on, in order.
func ProcessCores(pid int) ([]int, error) {
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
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
	return below(pid, parents), nil
}
