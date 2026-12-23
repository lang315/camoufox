package camoufox

import "runtime"

// ExeName is name as a fake browser's executable: LookPath finds only a file
// with an executable extension on Windows.
func ExeName(name string) string {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}
