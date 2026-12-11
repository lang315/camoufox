//go:build darwin

package camoufox

import (
	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

func init() { hostDisplay = probeDisplay }

// cgRect is CGRect: NSScreen reports points, the unit Firefox lays its windows out in.
type cgRect struct{ x, y, width, height float64 }

// probeDisplay reads NSScreen.frame and visibleFrame, as display.py does through
// AppKit; no cgo, so it builds with CGO_ENABLED=0. A host without AppKit reads as unprobed.
func probeDisplay() *Display {
	if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_LAZY|purego.RTLD_GLOBAL); err != nil {
		return nil
	}
	screens := objc.ID(objc.GetClass("NSScreen")).Send(objc.RegisterName("screens"))
	count := objc.Send[uint](screens, objc.RegisterName("count"))
	var monitors []monitor
	for i := uint(0); i < count; i++ {
		screen := screens.Send(objc.RegisterName("objectAtIndex:"), i)
		frame := objc.Send[cgRect](screen, objc.RegisterName("frame"))
		visible := objc.Send[cgRect](screen, objc.RegisterName("visibleFrame"))
		monitors = append(monitors, monitor{width: uint32(frame.width), height: uint32(frame.height), visibleHeight: uint32(visible.height)})
	}
	return roomiest(monitors)
}
