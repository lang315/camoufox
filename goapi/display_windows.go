//go:build windows

package camoufox

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

func init() { hostDisplay = probeDisplay }

var (
	user32                = windows.NewLazySystemDLL("user32.dll")
	shcore                = windows.NewLazySystemDLL("shcore.dll")
	procEnumDisplayMonits = user32.NewProc("EnumDisplayMonitors")
	procGetDpiForMonitor  = shcore.NewProc("GetDpiForMonitor")
)

const (
	mdtEffectiveDPI = 0    // shcore.h MDT_EFFECTIVE_DPI
	baseDPI         = 96.0 // 144 DPI is 150% scaling
)

// probeDisplay lists the monitors with EnumDisplayMonitors and reads each one's
// effective DPI, as display.py does: this process is not DPI aware, so a monitor
// reports in physical pixels where Firefox lays out in CSS pixels (#425).
func probeDisplay() *Display {
	var monitors []monitor
	callback := windows.NewCallback(func(handle windows.Handle, _ windows.Handle, rect *windows.Rect, _ uintptr) uintptr {
		m := monitor{width: uint32(rect.Right - rect.Left), height: uint32(rect.Bottom - rect.Top)}
		var dpiX, dpiY uint32
		// Before Windows 8.1 shcore is absent: the monitor then reads at scale 1.
		if procGetDpiForMonitor.Find() == nil {
			if hr, _, _ := procGetDpiForMonitor.Call(uintptr(handle), mdtEffectiveDPI, uintptr(unsafe.Pointer(&dpiX)), uintptr(unsafe.Pointer(&dpiY))); hr == 0 && dpiX > 0 {
				m.scale = float64(dpiX) / baseDPI
			}
		}
		monitors = append(monitors, m)
		return 1
	})
	if ok, _, _ := procEnumDisplayMonits.Call(0, 0, callback, 0); ok == 0 {
		return nil
	}
	return roomiest(monitors)
}
