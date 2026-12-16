//go:build windows

package camoufox

import "golang.org/x/sys/windows"

// diskCapacity is shutil.disk_usage(path).total: GetDiskFreeSpaceEx's total number of bytes.
func diskCapacity(path string) (uint64, bool) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, false
	}
	var free, total, totalFree uint64
	if windows.GetDiskFreeSpaceEx(p, &free, &total, &totalFree) != nil {
		return 0, false
	}
	return total, true
}
