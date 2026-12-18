package browser

import (
	"strconv"
	"strings"
)

// version is pkgman.Version: a build compared by its dotted parts alone, so
// beta.9 < beta.19, alpha.* < beta.*, and a bare "1" above every build.
type version struct {
	version string
	build   string
	rel     [6]int
}

func newVersion(build string) version { return version{build: build, rel: sortedRel(build)} }

func sortedRel(build string) [6]int {
	var rel [6]int
	for i, part := range strings.Split(build, ".") {
		if i >= len(rel) {
			break
		}
		if n, err := strconv.Atoi(part); err == nil && isDigits(part) {
			rel[i] = n
		} else if part != "" {
			rel[i] = int([]rune(part)[0]) - 1024
		}
	}
	return rel
}

func (v version) alpha() bool { return strings.EqualFold(strings.Split(v.build, ".")[0], "alpha") }

func compareBuilds(a, b version) int {
	for i := range a.rel {
		if a.rel[i] != b.rel[i] {
			if a.rel[i] < b.rel[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func isDigits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}
