//go:build linux || windows

package camoufox

import (
	"errors"
	"fmt"
	"io"
	"math/bits"
	"math/rand/v2"
	"os"
	"strings"
)

// pinWarnings is where a refused pin is reported. Tests replace it.
var pinWarnings io.Writer = os.Stderr

// pinStart draws where a pinned browser's cores start. Not the launch's Rand:
// the start is no part of the identity. Tests replace it.
var pinStart = rand.IntN

// warnUnpinned is cpu_affinity.pin_driver's warning: the identity reports count
// cores, and the browser runs on every core a page can measure.
func warnUnpinned(count int, reason error) {
	printLeak(pinWarnings, strings.NewReplacer("{count}", fmt.Sprint(count), "{reason}", reason.Error()).
		Replace(leakWarning("cpu_pin_failed").text()))
}

// pickCores is cpu_affinity._pick: count adjacent cores from a random start,
// wrapping. Always taking the first ones would stack every browser of a host on
// them, and adjacent cores keep the SMT topology a machine of that size has.
func pickCores(cores []int, count int) []int {
	start := pinStart(len(cores))
	picked := make([]int, count)
	for i := range picked {
		picked[i] = cores[(start+i)%len(cores)]
	}
	return picked
}

// pinByMask is pinProcess without the Windows calls, so every host's tests run
// it: before is the process's affinity mask (0: unreadable) and set writes one.
func pinByMask(count int, before uintptr, set func(uintptr) error) {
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
	if err := set(mask); err != nil {
		warnUnpinned(count, fmt.Errorf("Windows refused the affinity mask: %w", err))
	}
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
