package fingerprint

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"

	"github.com/lang315/camoufox/goapi/internal/pyrandom"
)

// RandomFontSubset mirrors _generate_random_font_subset
// (python/src/camoufox/fingerprints.py): the font list of one real machine of
// the OS, a whole list recorded from Firefox there and never changed
// (ci/tribal-rules.yml, font-lists-are-recorded-whole).
//
// native: the identity is the host's own macOS or Windows, where the browser
// renders the real system fonts. Only what every version of the OS ships is
// claimed then: a recorded list names families the host may lack, which would
// render as a fallback a page can see.
//
// seed is the identity's (IdentitySeed): the draw is Python's random.Random(seed),
// so an identity has the same fonts on every launch and in both launchers.
func RandomFontSubset(targetOS string, native bool, seed uint64) ([]string, error) {
	key := osKey(targetOS)
	if !native {
		return slices.Clone(pickFontList(key, seed).Fonts), nil
	}
	result := slices.Clone(essentialFonts[key])
	// A Windows 10 host cannot render the Windows 11 families.
	if key == "win" && !hostHasWindows11Fonts() {
		result = slices.DeleteFunc(result, func(f string) bool {
			return slices.Contains(launcher.Windows11MarkerFonts, f)
		})
	}
	return result, nil
}

// pickFontList draws the recorded list an identity has, by its weight
// (_pick_font_list). The fonts and the Linux voices both call it with the
// identity's seed, so they are one machine's.
func pickFontList(key string, seed uint64) *fontList {
	lists := fontLists[key]
	roll, cumulative := pyrandom.New(seed).Random(), 0.0
	for i := range lists {
		cumulative += lists[i].P
		if roll < cumulative {
			return &lists[i]
		}
	}
	return &lists[len(lists)-1]
}

// hostHasWindows11Fonts reports whether this Windows host ships Segoe UI
// Variable, present on every Windows 11 install and on no Windows 10
// (_host_has_variant_fonts). A variable so tests can stand in for a host.
var hostHasWindows11Fonts = func() bool {
	windir := os.Getenv("WINDIR")
	if windir == "" {
		windir = `C:\Windows`
	}
	_, err := os.Stat(filepath.Join(windir, "Fonts", "SegUIVar.ttf"))
	return err == nil
}

// setOf returns a string→true map for membership tests.
func setOf(xs []string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

// AppendMissing returns xs with any element of extras that is not
// already present appended at the end.
func AppendMissing(xs []string, extras []string) []string {
	have := setOf(xs)
	for _, e := range extras {
		if !have[e] {
			xs = append(xs, e)
			have[e] = true
		}
	}
	return xs
}

// rngInt returns a uniform int in [0, n).
func rngInt(rng *rand.Rand, n int) int {
	if rng == nil {
		return rand.IntN(n)
	}
	return rng.IntN(n)
}
