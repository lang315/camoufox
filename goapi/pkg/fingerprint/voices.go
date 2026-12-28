package fingerprint

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/lang315/camoufox/goapi/internal/pyrandom"
	"github.com/lang315/camoufox/goapi/pkg/config"
)

// Copies of pythonlib's voice model, kept byte-identical by data_drift_test.go.
var (
	//go:embed data/voice-manifests.json
	rawVoiceManifests []byte
	//go:embed data/voice-uris.json
	rawVoiceURIs []byte
)

type voicePack struct {
	OneCore     []string `json:"oneCore"`
	Desktop     []string `json:"desktop"`
	DesktopProb float64  `json:"desktopProb"`
	Weight      float64  `json:"weight"`
}

type voiceAddition struct {
	Kind           string     `json:"kind"`
	Prob           float64    `json:"prob"`
	Deferred       bool       `json:"deferred"`
	RequiresLocale string     `json:"requiresLocale"`
	Voices         []string   `json:"voices"`
	Groups         []string   `json:"groups"`
	Sizes          []drawSize `json:"sizes"`
}

// speechdRelease is one Ubuntu release's speech-dispatcher grid.
type speechdRelease struct {
	Speechd config.SpeechdGrid `json:"speechd"`
}

type voiceManifest struct {
	Releases    map[string]speechdRelease `json:"releases"`
	SystemVoice struct {
		Default string `json:"default"`
	} `json:"systemVoice"`
	Base           []string             `json:"base"`
	LangPacks      map[string]voicePack `json:"langPacks"`
	FallbackLocale string               `json:"fallbackLocale"`
	Additions      []voiceAddition      `json:"additions"`
	packOrder      []string             // langPacks keys in file order
}

var (
	voiceManifests = loadVoiceManifests()
	voiceURIs      = mustParse[map[string]map[string]string](rawVoiceURIs)
)

func loadVoiceManifests() map[string]voiceManifest {
	ms := mustParse[map[string]voiceManifest](rawVoiceManifests)
	// pythonlib falls back to the first language pack in file order, which a Go
	// map does not keep.
	raw := mustParse[map[string]struct {
		LangPacks json.RawMessage `json:"langPacks"`
	}](rawVoiceManifests)
	for k, m := range ms {
		m.packOrder = objectKeys(raw[k].LangPacks)
		ms[k] = m
	}
	return ms
}

// objectKeys returns a JSON object's keys in file order.
func objectKeys(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	var keys []string
	if _, err := dec.Token(); err != nil {
		panic("fingerprint: embedded data: " + err.Error())
	}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			panic("fingerprint: embedded data: " + err.Error())
		}
		keys = append(keys, tok.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			panic("fingerprint: embedded data: " + err.Error())
		}
	}
	return keys
}

// RandomVoices mirrors _generate_random_voice_subset
// (python/src/camoufox/fingerprints.py): the speech voices a stock machine of
// the OS exposes (voice-manifests.json). Windows: the display locale's OneCore
// pack, sometimes its legacy Desktop voices and extra packs; macOS: the
// compact and Eloquence base plus rare downloads; Linux: speech-dispatcher's
// espeak-ng list. No voice is the default: stock Firefox marks none.
//
// seed is the identity's (IdentitySeed), as RandomFontSubset takes it: a Linux
// identity's voices then come from the release its fonts came from.
func RandomVoices(targetOS, locale string, seed uint64) ([]config.Voice, error) {
	rng := pyrandom.New(seed)
	key := osKey(targetOS)
	m, ok := voiceManifests[key]
	if !ok {
		return nil, fmt.Errorf("fingerprint: no voice manifest for %q", key)
	}
	if key == "lin" {
		grid, err := SpeechdGrid(seed)
		if err != nil {
			return nil, err
		}
		return ExpandSpeechdGrid(grid), nil
	}
	var out, legacy []string
	seen := map[string]bool{}
	add := func(entries []string) {
		for _, e := range entries {
			if !seen[e] {
				seen[e] = true
				out = append(out, e)
			}
		}
	}
	takePack := func(p voicePack) {
		add(p.OneCore)
		if len(p.Desktop) > 0 && rng.Random() < p.DesktopProb {
			for _, e := range p.Desktop {
				if !slices.Contains(legacy, e) {
					legacy = append(legacy, e)
				}
			}
		}
	}

	add(m.Base)
	chosen := map[string]bool{}
	if len(m.LangPacks) > 0 {
		k := displayPack(m, locale)
		chosen[k] = true
		takePack(m.LangPacks[k])
	}
	for _, a := range m.Additions {
		if a.Deferred {
			continue
		}
		if a.RequiresLocale != "" && !strings.HasPrefix(strings.ToLower(locale), strings.ToLower(a.RequiresLocale)) {
			continue
		}
		if rng.Random() >= a.Prob {
			continue
		}
		switch a.Kind {
		case "bundle":
			add(a.Voices)
		case "alacarte":
			// Without sizes Python still picks from its one-size default, which rolls.
			sizes := a.Sizes
			if len(sizes) == 0 {
				sizes = []drawSize{{N: 1, W: 1}}
			}
			n := sizes[weightedIndex(rng, len(sizes), func(i int) float64 { return sizes[i].W })].N
			for _, e := range weightedSample(rng, a.Voices, n, func(string) float64 { return 1 }) {
				if seen[e] {
					continue
				}
				seen[e] = true
				// A downloaded voice sits in its alphabetical place.
				idx := slices.IndexFunc(out, func(v string) bool { return strings.ToLower(v) > strings.ToLower(e) })
				if idx < 0 {
					idx = len(out)
				}
				out = slices.Insert(out, idx, e)
			}
		case "groups":
			if len(m.LangPacks) == 0 {
				continue
			}
			var eligible []string
			for _, g := range a.Groups {
				if _, ok := m.LangPacks[g]; ok && !chosen[g] {
					eligible = append(eligible, g)
				}
			}
			if len(eligible) == 0 {
				continue
			}
			n := len(eligible)
			if len(a.Sizes) > 0 {
				n = a.Sizes[weightedIndex(rng, len(a.Sizes), func(i int) float64 { return a.Sizes[i].W })].N
			}
			weight := func(g string) float64 {
				if w := m.LangPacks[g].Weight; w != 0 {
					return w
				}
				return 0.01
			}
			for _, g := range weightedSample(rng, eligible, n, weight) {
				chosen[g] = true
				takePack(m.LangPacks[g])
			}
		}
	}

	voices := make([]config.Voice, 0, len(out)+len(legacy))
	for _, e := range append(out, legacy...) {
		name, lang, vtype := splitVoiceEntry(e)
		voices = append(voices, config.Voice{
			VoiceURI:       voiceURI(key, name, lang),
			Name:           name,
			Lang:           lang,
			IsLocalService: vtype == "local",
		})
	}
	// macOS marks its system voice default; Windows (SAPI) and Linux mark none.
	if m.SystemVoice.Default != "" {
		for i := range voices {
			if voices[i].Name == m.SystemVoice.Default {
				voices[i].IsDefault = true
				break
			}
		}
	}
	return voices, nil
}

// SpeechdGrid is _speechd_grid: the speech-dispatcher grid of the Ubuntu
// release the identity runs, the one RandomFontSubset's list for seed shows.
func SpeechdGrid(seed uint64) (config.SpeechdGrid, error) {
	release := pickFontList("lin", seed).Release
	r, ok := voiceManifests["lin"].Releases[release]
	if !ok {
		return config.SpeechdGrid{}, fmt.Errorf("fingerprint: no Linux voice grid for release %q", release)
	}
	return r.Speechd, nil
}

// SpeechdGridBeside is _speechd_grid for a list that is not the seed's draw: the
// grid of the longest recorded list fonts holds; false when it holds none.
func SpeechdGridBeside(fonts []string) (config.SpeechdGrid, bool) {
	own := make(map[string]bool, len(fonts))
	for _, f := range fonts {
		own[f] = true
	}
	var held fontList
	for _, l := range fontLists["lin"] {
		if len(l.Fonts) > len(held.Fonts) && !slices.ContainsFunc(l.Fonts, func(f string) bool { return !own[f] }) {
			held = l
		}
	}
	r, ok := voiceManifests["lin"].Releases[held.Release]
	return r.Speechd, ok
}

// ExpandSpeechdGrid is _speechd_voices over _generate_random_voice_subset's
// Linux branch: each language alone, then with every variant. SpeechDispatcher
// registers voices as local only when one is named "default"; espeak-ng has none.
func ExpandSpeechdGrid(g config.SpeechdGrid) []config.Voice {
	voices := make([]config.Voice, 0, len(g.Languages)*(1+len(g.Variants)))
	for _, l := range g.Languages {
		name, lang := l[0], l[1]
		voices = append(voices, config.Voice{VoiceURI: voiceURI("lin", name, lang), Name: name, Lang: lang})
		for _, v := range g.Variants {
			voices = append(voices, config.Voice{VoiceURI: voiceURI("lin", name+"+"+v, lang), Name: name + "+" + v, Lang: lang})
		}
	}
	return voices
}

// displayPack is _resolve_display_pack: the locale's own pack, else the first
// pack of its language, else the manifest's fallback.
func displayPack(m voiceManifest, locale string) string {
	if locale != "" {
		if _, ok := m.LangPacks[locale]; ok {
			return locale
		}
		lang := strings.ToLower(strings.SplitN(locale, "-", 2)[0])
		for _, k := range m.packOrder {
			if strings.ToLower(strings.SplitN(k, "-", 2)[0]) == lang {
				return k
			}
		}
	}
	fallback := m.FallbackLocale
	if fallback == "" {
		fallback = "en-US"
	}
	if _, ok := m.LangPacks[fallback]; ok {
		return fallback
	}
	return m.packOrder[0]
}

// weightedIndex is _weighted_pick over n items.
func weightedIndex(rng *pyrandom.Random, n int, w func(int) float64) int {
	total := 0.0
	for i := range n {
		total += w(i)
	}
	r := rng.Random() * total
	for i := range n {
		r -= w(i)
		if r <= 0 {
			return i
		}
	}
	return n - 1
}

// weightedSample is _weighted_sample: k items without replacement.
func weightedSample(rng *pyrandom.Random, items []string, k int, w func(string) float64) []string {
	pool := slices.Clone(items)
	var out []string
	for len(pool) > 0 && len(out) < k {
		i := weightedIndex(rng, len(pool), func(i int) float64 { return w(pool[i]) })
		out = append(out, pool[i])
		pool = slices.Delete(pool, i, i+1)
	}
	return out
}

// splitVoiceEntry splits a "Name:lang:type" entry from the right.
func splitVoiceEntry(e string) (name, lang, vtype string) {
	parts := strings.Split(e, ":")
	n := len(parts)
	return strings.Join(parts[:n-2], ":"), parts[n-2], parts[n-1]
}

// voiceURI is _voice_uri: the voiceURI real Firefox emits for the OS backend.
func voiceURI(key, name, lang string) string {
	switch key {
	case "lin":
		// SpeechDispatcherService.cpp: NS_EscapeURL(name, OnlyNonASCII|Spaces).
		var b strings.Builder
		for _, c := range []byte(name) {
			switch {
			case c == ' ':
				b.WriteString("%20")
			case c > 0x7f:
				fmt.Fprintf(&b, "%%%02X", c)
			default:
				b.WriteByte(c)
			}
		}
		return "urn:moz-tts:speechd:" + b.String() + "?" + lang
	case "win":
		// SapiService.cpp: the name verbatim.
		return "urn:moz-tts:sapi:" + name + "?" + lang
	}
	if uri, ok := voiceURIs["mac"][name+"|"+lang]; ok {
		return uri
	}
	// Outside the captured catalogue the identifier follows Apple's families.
	// pythonlib NFKD-folds the name first; every such name is ASCII
	// (TestMacVoicesOutsideTheCatalogueAreASCII), so dropping the rest matches.
	ascii := strings.Map(func(r rune) rune {
		if r < 0x80 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return r
		}
		return -1
	}, name)
	switch {
	case slices.Contains(launcher.MacNoveltyVoices, name):
		return "urn:moz-tts:osx:com.apple.speech.synthesis.voice." + ascii
	case slices.Contains(launcher.MacEloquenceVoices, name):
		return "urn:moz-tts:osx:com.apple.eloquence." + lang + "." + ascii
	}
	return "urn:moz-tts:osx:com.apple.voice.compact." + lang + "." + ascii
}
