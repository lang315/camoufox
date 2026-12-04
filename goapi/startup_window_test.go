package camoufox_test

import (
	"context"
	"testing"
	"time"

	camoufox "github.com/lang315/camoufox/goapi"
)

// A launch opens no window of its own (#454). Without -silent Firefox opens a startup window
// that the first NewPage window then waits behind; on Windows that took seconds while a startup
// cache was written (#561 removed the cache). The count needs no clock: NewPage returns after its
// own attach event, and the read loop handles events in order, so a startup window's attach is
// counted by then.
func TestLaunchOpensNoWindowBeforeNewPage(t *testing.T) {
	bin := browserBinary(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	b, err := camoufox.Launch(ctx, camoufox.WithExecutablePath(bin), camoufox.WithHeadless(true))
	if err != nil {
		t.Fatalf("launch: %v", err)
	}
	t.Cleanup(func() { _ = b.Close() })
	if _, err := b.DefaultContext().NewPage(ctx); err != nil {
		t.Fatalf("NewPage: %v", err)
	}
	if got := camoufox.PageTargetCount(b); got != 1 {
		t.Errorf("the browser attached %d page targets after one NewPage, want 1: Launch opened a startup window", got)
	}
}
