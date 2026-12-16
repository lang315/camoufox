//go:build !linux && !darwin && !windows

package camoufox

// diskCapacity has nothing to ask here: the launch leaves the quota to Gecko.
func diskCapacity(string) (uint64, bool) { return 0, false }
