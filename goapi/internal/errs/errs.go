// Package errs holds the sentinels behind the root package's exported errors,
// one per Python exception (python/src/camoufox/exceptions.py). The packages
// under pkg/ cannot import the root, so they tag their errors with these.
package errs

// Kind is one Python exception. errors.Is matches an error to its kind and to
// every ancestor of it, as except LocaleError catches UnknownIPLocation.
type Kind struct {
	name   string
	parent *Kind
}

var (
	Locale            = &Kind{name: "LocaleError"}
	UnknownIPLocation = &Kind{"UnknownIPLocation", Locale}
	InvalidLocale     = &Kind{"InvalidLocale", Locale}
	UnknownTerritory  = &Kind{"UnknownTerritory", InvalidLocale}

	InvalidIP             = &Kind{name: "InvalidIP"}
	InvalidProxy          = &Kind{name: "InvalidProxy"}
	InvalidOS             = &Kind{name: "InvalidOS"}
	InvalidAddonPath      = &Kind{name: "InvalidAddonPath"}
	InvalidPropertyType   = &Kind{name: "InvalidPropertyType"}
	NonFirefoxFingerprint = &Kind{name: "NonFirefoxFingerprint"}
	CamoufoxNotInstalled  = &Kind{name: "CamoufoxNotInstalled"}

	MissingRelease          = &Kind{name: "MissingRelease"}
	CorruptedDownload       = &Kind{name: "CorruptedDownload"}
	UnsupportedArchitecture = &Kind{name: "UnsupportedArchitecture"}
	UnsupportedOS           = &Kind{name: "UnsupportedOS"}

	VirtualDisplayError        = &Kind{name: "VirtualDisplayError"}
	CannotFindXvfb             = &Kind{"CannotFindXvfb", VirtualDisplayError}
	CannotExecuteXvfb          = &Kind{"CannotExecuteXvfb", VirtualDisplayError}
	VirtualDisplayNotSupported = &Kind{"VirtualDisplayNotSupported", VirtualDisplayError}

	GpuDisplayError       = &Kind{"GpuDisplayError", VirtualDisplayError}
	NoGpuFound            = &Kind{"NoGpuFound", GpuDisplayError}
	AmbiguousGpuSelection = &Kind{"AmbiguousGpuSelection", GpuDisplayError}
	GpuNotFound           = &Kind{"GpuNotFound", GpuDisplayError}
	CannotFindXorg        = &Kind{"CannotFindXorg", GpuDisplayError}
	CannotExecuteXorg     = &Kind{"CannotExecuteXorg", GpuDisplayError}
	GpuVtTakeover         = &Kind{"GpuVtTakeover", GpuDisplayError}
	GpuSoftwareFallback   = &Kind{"GpuSoftwareFallback", GpuDisplayError}
)

// Name is the Python exception's name.
func (k *Kind) Name() string { return k.name }

func (k *Kind) Error() string { return k.name }

// Is reports whether target is k's ancestor.
func (k *Kind) Is(target error) bool {
	for p := k.parent; p != nil; p = p.parent {
		if target == error(p) {
			return true
		}
	}
	return false
}

type tagged struct {
	kind *Kind
	err  error
}

// Tag is err, which keeps its message, as a kind of exception too.
func Tag(kind *Kind, err error) error { return &tagged{kind, err} }

func (e *tagged) Error() string   { return e.err.Error() }
func (e *tagged) Unwrap() []error { return []error{e.kind, e.err} }
