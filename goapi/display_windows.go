//go:build windows

package camoufox

import (
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32                 = windows.NewLazySystemDLL("user32.dll")
	shcore                 = windows.NewLazySystemDLL("shcore.dll")
	procEnumDisplayMonitor = user32.NewProc("EnumDisplayMonitors")
	procSetThreadDPICtx    = user32.NewProc("SetThreadDpiAwarenessContext")
	procGetDpiForMonitor   = shcore.NewProc("GetDpiForMonitor")
)

const (
	mdtEffectiveDPI = 0    // shcore.h MDT_EFFECTIVE_DPI
	baseDPI         = 96.0 // 144 DPI is 150% scaling
	// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2, the handle -4.
	perMonitorAwareV2 = ^uintptr(3)
)

// probing is held while enumerateMonitors fills enumerated: Windows keeps every
// callback for the life of the process, so the one below is made once.
var (
	probing    sync.Mutex
	enumerated []monitor
	enumerate  = windows.NewCallback(func(handle windows.Handle, _ windows.Handle, rect *windows.Rect, _ uintptr) uintptr {
		m := monitor{width: uint32(rect.Right - rect.Left), height: uint32(rect.Bottom - rect.Top)}
		var dpiX, dpiY uint32
		if procGetDpiForMonitor.Find() == nil {
			if hr, _, _ := procGetDpiForMonitor.Call(uintptr(handle), mdtEffectiveDPI, uintptr(unsafe.Pointer(&dpiX)), uintptr(unsafe.Pointer(&dpiY))); hr == 0 && dpiX > 0 {
				m.scale = float64(dpiX) / baseDPI
			}
		}
		enumerated = append(enumerated, m)
		return 1
	})
)

// probeDisplay lists the monitors with EnumDisplayMonitors and reads each one's
// effective DPI, as display.py does (#425). A process that is not DPI aware is
// handed scaled rectangles, which the DPI would then divide again, so the thread
// asks for physical ones first, the awareness screeninfo gives Python's.
// Before Windows 10 1607 no per-thread awareness exists: the rectangles are then
// already in CSS pixels and no scale applies.
func probeDisplay() *Display {
	probing.Lock()
	defer probing.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	aware := procSetThreadDPICtx.Find() == nil
	if aware {
		previous, _, _ := procSetThreadDPICtx.Call(perMonitorAwareV2)
		defer procSetThreadDPICtx.Call(previous)
	}
	enumerated = nil
	if ok, _, _ := procEnumDisplayMonitor.Call(0, 0, enumerate, 0); ok == 0 {
		return nil
	}
	if !aware {
		for i := range enumerated {
			enumerated[i].scale = 0
		}
	}
	return roomiest(enumerated)
}
