package proxy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func hosts(t *testing.T, bodies ...string) (urls []string, hits *atomic.Int32) {
	t.Helper()
	hits = new(atomic.Int32)
	for _, body := range bodies {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			if body == "" {
				http.Error(w, "down", http.StatusBadGateway)
				return
			}
			w.Write([]byte(body))
		}))
		t.Cleanup(srv.Close)
		urls = append(urls, srv.URL)
	}
	old := ipHosts
	ipHosts = urls
	t.Cleanup(func() { ipHosts = old; publicIPs = sync.Map{} })
	return urls, hits
}

// The first host that answers with an IP wins; one that errors or answers with
// anything else is passed over.
func TestPublicIPSkipsHostsThatDoNotAnswerWithAnIP(t *testing.T) {
	hosts(t, "", "<html>blocked</html>", " 203.0.113.9\n", "198.51.100.1")
	ip, err := PublicIP(context.Background(), nil, time.Second)
	if err != nil || ip != "203.0.113.9" {
		t.Errorf("PublicIP = %q, %v; want 203.0.113.9", ip, err)
	}
}

func TestPublicIPFailsNamingTheLastFailure(t *testing.T) {
	hosts(t, "", "nope")
	_, err := PublicIP(context.Background(), nil, time.Second)
	if err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("error %v, want the last host's answer named", err)
	}
}

// An answer is kept per proxy; a failure is not.
func TestPublicIPIsCachedPerProxy(t *testing.T) {
	_, hits := hosts(t, "203.0.113.9")
	for i := 0; i < 2; i++ {
		if _, err := PublicIP(context.Background(), nil, time.Second); err != nil {
			t.Fatal(err)
		}
	}
	if hits.Load() != 1 {
		t.Errorf("%d requests for two lookups without a proxy, want 1", hits.Load())
	}
	// A proxy that cannot be reached has its own entry and nothing cached.
	p := &Proxy{Server: "http://127.0.0.1:1"}
	for i := 0; i < 2; i++ {
		if _, err := PublicIP(context.Background(), p, time.Second); err == nil {
			t.Fatal("a dead proxy answered")
		}
	}
	if hits.Load() != 1 {
		t.Errorf("a dead proxy reached a host (%d requests)", hits.Load())
	}
}
