package camoufox

import (
	"io"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/juggler"
)

// waitCountingProc stands in for a browser process. Like exec.Cmd, it keeps
// state in Wait, so two concurrent Waits are a data race for -race to report.
type waitCountingProc struct {
	waits int
	exit  chan struct{}
	once  sync.Once
}

func (p *waitCountingProc) stop() { p.once.Do(func() { close(p.exit) }) }

func (p *waitCountingProc) Signal(os.Signal) error { p.stop(); return nil }
func (p *waitCountingProc) Kill() error            { p.stop(); return nil }
func (p *waitCountingProc) Wait() error {
	p.waits++
	<-p.exit
	return nil
}

func TestBrowserCloseConcurrentCallsTearDownOnce(t *testing.T) {
	proc := &waitCountingProc{exit: make(chan struct{})}
	conn := juggler.NewConnection(juggler.NewPipe(eofReader{}, io.Discard, nil))
	b := &Browser{proc: proc, conn: conn, root: conn.RootSession()}

	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := b.Close(); err != nil {
				t.Errorf("Close: %v", err)
			}
		}()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("concurrent Close calls did not return")
	}
	if proc.waits != 1 {
		t.Errorf("the process was waited on %d times, want 1", proc.waits)
	}
}

// eofReader is a pipe whose browser has already gone, so Close's graceful
// Browser.close fails at once instead of waiting out its timeout.
type eofReader struct{}

func (eofReader) Read([]byte) (int, error) { return 0, io.EOF }
