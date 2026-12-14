//go:build linux || windows

package camoufox

import "slices"

// below is every process under root, given each process's parent. A parent ID a
// dead process left can be reused, so the links may hold a cycle.
func below(root int, parents map[int]int) []int {
	var out []int
	seen := map[int]bool{root: true}
	for queue := []int{root}; len(queue) > 0; queue = queue[1:] {
		for child, parent := range parents {
			if parent == queue[0] && !seen[child] {
				seen[child] = true
				out = append(out, child)
				queue = append(queue, child)
			}
		}
	}
	slices.Sort(out)
	return out
}
