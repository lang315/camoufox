package fingerprint

import (
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
)

// #597: an identity the caller pinned presents the same fonts and voices on
// every launch, whatever else a launch draws; a list that changes under an
// otherwise identical device reads as a spoofed browser (daijro/camoufox#442).
func TestAPinnedIdentityKeepsItsFontsAndVoices(t *testing.T) {
	pf, err := loadPresets("")
	if err != nil {
		t.Fatal(err)
	}
	for _, osName := range []string{"windows", "macos", "linux"} {
		preset := pf.Presets[presetKey(osName)][0]
		var first *config.Config
		for launch := range uint64(4) {
			cfg := &config.Config{}
			opts := Options{OS: osName, Preset: &preset, HostCPUs: 8, Rand: rand.New(rand.NewPCG(launch, 597))}
			if err := Generate(cfg, opts); err != nil {
				t.Fatal(err)
			}
			if first == nil {
				first = cfg
				continue
			}
			if !reflect.DeepEqual(cfg.Fonts, first.Fonts) || !reflect.DeepEqual(cfg.Voices, first.Voices) ||
				!reflect.DeepEqual(cfg.VoicesSpeechd, first.VoicesSpeechd) {
				t.Fatalf("%s: launch %d of the same preset drew other fonts or voices", osName, launch)
			}
		}
	}
}
