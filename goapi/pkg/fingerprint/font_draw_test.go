package fingerprint

import (
	"math"
	"reflect"
	"slices"
	"testing"
)

// Every non-native draw is one whole recorded list, drawn at its weight, and the
// Linux voices of the same seed are the release that list shows (#790).
func TestFontDrawIsAWholeRecordedList(t *testing.T) {
	const n = 1500
	for _, osName := range []string{"windows", "macos", "linux"} {
		lists := fontLists[osKey(osName)]
		seen := make([]int, len(lists))
		releases := map[string]bool{}
		for seed := range uint64(n) {
			fonts, err := RandomFontSubset(osName, false, seed)
			if err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(lists, func(l fontList) bool { return slices.Equal(l.Fonts, fonts) })
			if i < 0 {
				t.Fatalf("%s seed %d: the draw is no recorded list", osName, seed)
			}
			seen[i]++
			if osName != "linux" {
				continue
			}
			releases[lists[i].Release] = true
			grid, err := SpeechdGrid(seed)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(grid, voiceManifests["lin"].Releases[lists[i].Release].Speechd) {
				t.Fatalf("seed %d: the voices are not %s's, the release of the drawn list", seed, lists[i].Release)
			}
		}
		for i, l := range lists {
			slack := 5*math.Sqrt(l.P*(1-l.P)/n) + 1.0/n
			if got := float64(seen[i]) / n; math.Abs(got-l.P) > slack {
				t.Errorf("%s list %d: drawn %.4f of the time, recorded %.4f", osName, i, got, l.P)
			}
		}
		if osName == "linux" && len(releases) != len(voiceManifests["lin"].Releases) {
			t.Errorf("only the releases %v were drawn", releases)
		}
	}
}

func TestACallerCannotChangeTheRecordedList(t *testing.T) {
	first, err := RandomFontSubset("windows", false, 1)
	if err != nil {
		t.Fatal(err)
	}
	first[0] = "My Font"
	if again, _ := RandomFontSubset("windows", false, 1); again[0] == "My Font" {
		t.Fatal("a draw shares its slice with the recorded list")
	}
}

// A native identity claims exactly its OS's essential fonts (on a Windows 11
// host, for Windows).
func TestNativeFontDrawIsTheEssentialSet(t *testing.T) {
	saved := hostHasWindows11Fonts
	t.Cleanup(func() { hostHasWindows11Fonts = saved })
	hostHasWindows11Fonts = func() bool { return true }
	for _, osName := range []string{"windows", "macos"} {
		fonts, err := RandomFontSubset(osName, true, 1)
		if err != nil {
			t.Fatal(err)
		}
		want, got := setOf(essentialFonts[osKey(osName)]), setOf(fonts)
		if len(got) != len(fonts) || len(got) != len(want) || slices.ContainsFunc(fonts, func(f string) bool { return !want[f] }) {
			t.Fatalf("%s: native draw has %d families, essential-fonts.json %d", osName, len(fonts), len(want))
		}
	}
}

// A Windows 10 host cannot render the Windows 11 families, so a native
// Windows identity there does not claim them.
func TestNativeWindowsDrawOnAWindows10Host(t *testing.T) {
	saved := hostHasWindows11Fonts
	t.Cleanup(func() { hostHasWindows11Fonts = saved })
	hostHasWindows11Fonts = func() bool { return false }
	fonts, err := RandomFontSubset("windows", true, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range launcher.Windows11MarkerFonts {
		if slices.Contains(fonts, f) {
			t.Fatalf("Windows 11 family %q claimed on a Windows 10 host", f)
		}
	}
}
