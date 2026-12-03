package camoufox_test

import (
	"os"
	"strings"

	camoufox "github.com/lang315/camoufox/goapi"
)

// diag454Args adds the arguments CAMOUFOX_TEST_EXTRA_ARGS names to a launch, for a diagnostic arm.
func diag454Args() camoufox.Option {
	return camoufox.WithArgs(strings.Fields(os.Getenv("CAMOUFOX_TEST_EXTRA_ARGS"))...)
}
