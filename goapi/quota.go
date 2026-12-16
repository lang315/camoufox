package camoufox

import (
	"math"
	"os"
	"path/filepath"
	"runtime"
)

// stockProfileDiskKB is dom.quotaManager.temporaryStorage.fixedLimit for this
// host, 0 for none. A variable so a test names the disk.
var stockProfileDiskKB = probeStockProfileDiskKB

// quotaLimitKB is utils.quota_limit_kb: half the capacity of a disk, in KB,
// clamped to the pref's int32.
func quotaLimitKB(total uint64) int32 {
	return int32(min(total/2/1024, math.MaxInt32))
}

// probeStockProfileDiskKB is utils._stock_profile_disk_capacity_kb. A page reads
// the storage quota through navigator.storage.estimate().quota, which Gecko
// derives from the disk of the profile. A throwaway profile under the system
// temp dir can sit on a RAM-sized tmpfs no stock profile lives on, so the pref
// names the disk a stock profile would live on.
func probeStockProfileDiskKB() int32 {
	home, err := os.UserHomeDir()
	if err != nil {
		return 0
	}
	var candidates []string
	switch runtime.GOOS {
	case "windows":
		first := home
		if appdata := os.Getenv("APPDATA"); appdata != "" {
			first = filepath.Join(appdata, "Mozilla")
		}
		candidates = []string{first, home}
	case "darwin":
		candidates = []string{filepath.Join(home, "Library", "Application Support", "Firefox"), home}
	default:
		candidates = []string{filepath.Join(home, ".mozilla"), home}
	}
	for _, dir := range candidates {
		// The directory only exists if Firefox has ever run here; walk up to the
		// first path that does, which is on the same filesystem anyway.
		for {
			if _, err := os.Stat(dir); err == nil {
				break
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
		if total, ok := diskCapacity(dir); ok && total > 0 {
			return quotaLimitKB(total)
		}
	}
	return 0
}
