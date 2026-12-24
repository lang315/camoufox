package camoufox_test

import (
	"bytes"
	"context"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi"
	"github.com/lang315/camoufox/goapi/pkg/juggler"
)

// #833: the managed display where /tmp/.X11-unix is read-only. It runs only
// under ci/readonly_x11.sh, which tests.yml runs it in.
func TestManagedDisplayUnderAReadOnlySocketFolder(t *testing.T) {
	if os.Getenv("CAMOUFOX_READONLY_X11") == "" {
		t.Skip("run it under ci/readonly_x11.sh")
	}
	bin := browserBinary(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	b, err := camoufox.Launch(ctx, camoufox.WithExecutablePath(bin), camoufox.WithManagedDisplay(),
		camoufox.WithOS("linux"), camoufox.WithIKnowWhatImDoing())
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	page, err := b.DefaultContext().NewPage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := page.Goto(ctx, `data:text/html,<body style="background:%23f00">`); err != nil {
		t.Fatal(err)
	}
	shot, err := page.Screenshot(ctx, juggler.PageScreenshotClip{Width: 4, Height: 4})
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(shot))
	if err != nil {
		t.Fatal(err)
	}
	if got := color.NRGBAModel.Convert(img.At(0, 0)); got != (color.NRGBA{R: 255, A: 255}) {
		t.Errorf("the page drew %v, not red", got)
	}
	if out, err := exec.Command("../ci/readonly_x11.sh", "check").CombinedOutput(); err != nil {
		t.Errorf("readonly_x11.sh check: %v: %s", err, out)
	}
}
