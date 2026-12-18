package camoufox

import "github.com/lang315/camoufox/goapi/internal/errs"

// Python's exceptions (python/src/camoufox/exceptions.py) that a launch or a
// context can raise here, for errors.Is. An error keeps its own message and
// matches its exception and the ones it descends from, as Python's
// except LocaleError catches UnknownIPLocation.
var (
	ErrInvalidIP             error = errs.InvalidIP
	ErrInvalidProxy          error = errs.InvalidProxy
	ErrInvalidOS             error = errs.InvalidOS
	ErrInvalidAddonPath      error = errs.InvalidAddonPath
	ErrInvalidPropertyType   error = errs.InvalidPropertyType
	ErrNonFirefoxFingerprint error = errs.NonFirefoxFingerprint
	ErrCamoufoxNotInstalled  error = errs.CamoufoxNotInstalled

	ErrMissingRelease          error = errs.MissingRelease
	ErrCorruptedDownload       error = errs.CorruptedDownload
	ErrUnsupportedArchitecture error = errs.UnsupportedArchitecture
	ErrUnsupportedOS           error = errs.UnsupportedOS

	ErrLocale            error = errs.Locale
	ErrUnknownIPLocation error = errs.UnknownIPLocation
	ErrInvalidLocale     error = errs.InvalidLocale
	ErrUnknownTerritory  error = errs.UnknownTerritory

	ErrCannotFindXvfb             error = errs.CannotFindXvfb
	ErrCannotExecuteXvfb          error = errs.CannotExecuteXvfb
	ErrVirtualDisplayNotSupported error = errs.VirtualDisplayNotSupported
	ErrVirtualDisplayError        error = errs.VirtualDisplayError

	ErrGpuDisplayError       error = errs.GpuDisplayError
	ErrNoGpuFound            error = errs.NoGpuFound
	ErrAmbiguousGpuSelection error = errs.AmbiguousGpuSelection
	ErrGpuNotFound           error = errs.GpuNotFound
	ErrCannotFindXorg        error = errs.CannotFindXorg
	ErrCannotExecuteXorg     error = errs.CannotExecuteXorg
	ErrGpuVtTakeover         error = errs.GpuVtTakeover
	ErrGpuSoftwareFallback   error = errs.GpuSoftwareFallback
)
