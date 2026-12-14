//go:build linux || windows

package camoufox

import "slices"

// below is every process under root, given each process's parent.
func below(root int, parents map[int]int) []int {
	var out []int
	for child, parent := range parents {
		if parent == root && child != root {
			out = append(out, child)
			out = append(out, below(child, parents)...)
		}
	}
	slices.Sort(out)
	return out
}
