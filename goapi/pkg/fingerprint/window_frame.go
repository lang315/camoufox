package fingerprint

// windowFrames is launcher-constants.json's windowFrame.
type windowFrames struct {
	Headless       map[string][2]uint32 `json:"headless"`
	VirtualDisplay [2]uint32            `json:"virtualDisplay"`
	WindowsHost    map[string][2]uint32 `json:"windowsHost"`
	Largest        [2]uint32            `json:"largest"`
}

// WindowFrame is fingerprints.py window_frame: the width and height a launch's
// windows add around the viewport. claimedOS is the launch's, since the widget
// is process-wide, and so every context has it (#882).
func WindowFrame(claimedOS, hostOS string, headless, virtualDisplay, maximized bool) [2]uint32 {
	t, key := launcher.WindowFrame, osKey(claimedOS)
	switch {
	case headless:
		if key == "lin" && maximized {
			key = "linMaximized"
		}
		return t.Headless[key]
	case virtualDisplay:
		return t.VirtualDisplay
	case osKey(hostOS) == "win":
		return t.WindowsHost[key]
	}
	// A desktop's window manager or a macOS host decides it: not known here.
	return t.Largest
}

// LargestWindowFrame is the frame of a window whose launch recorded none.
func LargestWindowFrame() [2]uint32 { return launcher.WindowFrame.Largest }

// TaskbarHeight is what the browser's baseline protection takes off targetOS's
// screen height for the available one.
func TaskbarHeight(targetOS string) uint32 { return launcher.BaselineTaskbarHeight[osKey(targetOS)] }
