//go:build linux

package camoufox

import "golang.org/x/sys/unix"

// diskCapacity is shutil.disk_usage(path).total: the filesystem's blocks at its fundamental block size.
func diskCapacity(path string) (uint64, bool) {
	var st unix.Statfs_t
	if unix.Statfs(path, &st) != nil {
		return 0, false
	}
	return st.Blocks * uint64(st.Frsize), true
}
