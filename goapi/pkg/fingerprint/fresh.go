package fingerprint

import (
	"math/rand/v2"

	"github.com/lang315/camoufox/goapi/internal/pyrandom"
)

// Draw is an fpgen fingerprint of one of oses ("windows" | "macos" | "linux";
// none: any, weighted as fpgen records them), as a launch draws one for an
// identity nothing describes. A caller that keeps it and launches with it again
// presents the same machine.
func Draw(oses ...string) (Fingerprint, error) {
	return generateFingerprint(pyrandom.New(rand.Uint64()), oses, Screen{}, false)
}
