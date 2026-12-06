package fingerprint

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"

	"github.com/lang315/camoufox/goapi/internal/pyrandom"
)

// RandomFontSubset mirrors _generate_random_font_subset
// (python/src/camoufox/fingerprints.py): the font list of one plausible machine.
// A machine runs one OS version, so one base (font-bases.json) is drawn by
// weight and kept whole; the essential floor is added, then each addition unit
// (font-groups.json) at its own measured probability, then the marker fonts.
//
// native: the identity is the host's own macOS or Windows, where the browser
// renders the real system fonts, so only the OS's essential fonts are claimed:
// an addition the host does not have would render as a fallback a page can see.
//
// seed is the identity's (IdentitySeed): the draw is Python's random.Random(seed),
// so an identity has the same fonts on every launch and in both launchers.
func RandomFontSubset(targetOS string, native bool, seed uint64) ([]string, error) {
	rng := pyrandom.New(seed)
	fonts, err := loadFonts()
	if err != nil {
		return nil, err
	}
	key := osKey(targetOS)
	full := fonts[key]
	essential := setOf(essentialFonts[key])

	if native {
		result := make([]string, 0, len(essential))
		inFull := setOf(full)
		for _, f := range full {
			if essential[f] {
				result = append(result, f)
			}
		}
		var extra []string
		for f := range essential {
			if !inFull[f] {
				extra = append(extra, f)
			}
		}
		slices.Sort(extra)
		result = append(result, extra...)
		// A Windows 10 host cannot render the Windows 11 families.
		if key == "win" && !hostHasWindows11Fonts() {
			result = slices.DeleteFunc(result, func(f string) bool {
				return slices.Contains(launcher.Windows11MarkerFonts, f)
			})
		}
		return result, nil
	}

	var result []string
	if release := pickRelease(key, rng); release != nil {
		result = slices.Clone(release.Fonts)
	}
	if len(result) == 0 {
		for _, f := range full {
			if essential[f] {
				result = append(result, f)
			}
		}
	}
	chosen := setOf(result)
	for _, f := range full {
		if essential[f] && !chosen[f] {
			result = append(result, f)
			chosen[f] = true
		}
	}
	for _, f := range drawUnits(key, rng, chosen) {
		if !chosen[f] {
			result = append(result, f)
			chosen[f] = true
		}
	}
	return appendMissing(result, launcher.MarkerFonts[key]), nil
}

// pickRelease draws the OS version a machine runs (_pick_release) by its
// weight: the identity's first draw, so its fonts and its Linux voices come
// from the same release. nil when the OS has no measured version.
func pickRelease(key string, rng *pyrandom.Random) *fontBase {
	bases := fontBases[key]
	if len(bases) == 0 {
		return nil
	}
	roll, cumulative := rng.Random(), 0.0
	for i := range bases {
		cumulative += bases[i].Weight
		if roll < cumulative {
			return &bases[i]
		}
	}
	return &bases[len(bases)-1]
}

// drawUnits returns the additions one machine has (_draw_units): a "bundle"
// unit is all or nothing; an "alacarte" unit, once present, contributes a
// count of its members drawn from its measured sizes. A unit that requires a
// locale is skipped, as pythonlib's launcher draws with none.
func drawUnits(key string, rng *pyrandom.Random, exclude map[string]bool) []string {
	var out []string
	for _, u := range fontUnits[key] {
		if u.RequiresLocale != "" || rng.Random() >= u.Prob {
			continue
		}
		members := slices.DeleteFunc(slices.Clone(u.Fonts), func(f string) bool { return exclude[f] })
		if len(members) == 0 {
			continue
		}
		if u.Kind == "alacarte" {
			// A unit without sizes still rolls, as Python's one-size default does.
			sizes := u.Sizes
			if len(sizes) == 0 {
				sizes = []drawSize{{N: len(members), W: 1}}
			}
			total := 0.0
			for _, sz := range sizes {
				total += sz.W
			}
			roll, cumulative := rng.Random()*total, 0.0
			count := sizes[len(sizes)-1].N
			for _, sz := range sizes {
				cumulative += sz.W
				if roll < cumulative {
					count = sz.N
					break
				}
			}
			members = pyrandom.Sample(rng, members, max(1, min(count, len(members))))
		}
		out = append(out, members...)
	}
	return out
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

// appendMissing returns xs with any element of extras that is not
// already present appended at the end.
func appendMissing(xs []string, extras []string) []string {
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
