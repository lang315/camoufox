//go:build linux || windows

package camoufox

import "math/rand/v2"

// pinStart draws where a pinned browser's cores start. Not the launch's Rand:
// the start is no part of the identity. Tests replace it.
var pinStart = rand.IntN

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
