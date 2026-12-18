// Package fakegithub stands in for GitHub's releases API and its asset host in
// tests of the browser fetch, so none of them reaches the network or writes to
// the real cache.
package fakegithub

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// Server serves one release with one asset. Set its fields before the code
// under test runs; they are read on each request.
type Server struct {
	// Digest is the asset's published sha256; it starts as the zip's own. A
	// blank one publishes no digest.
	Digest string
	// Interface, when above zero, adds a manifest.json asset that declares it.
	Interface int
	// ManifestStatus, when not zero, is the status manifest.json answers with.
	ManifestStatus int
	// Fail503 is the number of asset downloads answered 503 before one is served.
	Fail503 int

	name string
	zip  []byte

	mu       sync.Mutex
	requests []string
	auths    []string
}

// Authorizations are the Authorization header of every request seen, in order.
func (s *Server) Authorizations() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.auths...)
}

// Requests are the "host/path" of every request seen, in order.
func (s *Server) Requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.requests...)
}

// Start routes every request of http.DefaultTransport to a server that lists a
// release holding the asset name, and serves its zip, until the test ends.
func Start(t testing.TB, name string, zipBytes []byte) *Server {
	t.Helper()
	sum := sha256.Sum256(zipBytes)
	s := &Server{Digest: hex.EncodeToString(sum[:]), name: name, zip: zipBytes}
	Route(t, http.HandlerFunc(s.serve))
	return s
}

// Route sends every request of http.DefaultTransport to h until the test ends.
// The host the request was for is in its X-Original-Host header.
func Route(t testing.TB, h http.Handler) {
	t.Helper()
	srv := httptest.NewServer(h)
	old := http.DefaultTransport
	http.DefaultTransport = rewrite{srv: srv, next: old}
	t.Cleanup(func() {
		http.DefaultTransport = old
		srv.Close()
	})
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	host := r.Header.Get("X-Original-Host")
	s.mu.Lock()
	s.requests = append(s.requests, host+r.URL.Path)
	s.auths = append(s.auths, r.Header.Get("Authorization"))
	fail := s.Fail503 > 0 && strings.HasPrefix(r.URL.Path, "/download/")
	if fail {
		s.Fail503--
	}
	digest, iface, mstatus := s.Digest, s.Interface, s.ManifestStatus
	s.mu.Unlock()
	switch {
	case fail:
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	case host == "api.github.com" && strings.HasSuffix(r.URL.Path, "/releases"):
		asset := map[string]any{
			"id": 7, "name": s.name, "size": len(s.zip),
			"created_at": "2026-01-02T03:04:05Z", "updated_at": "2026-01-02T03:04:06Z",
			"browser_download_url": "https://github.com/download/" + s.name,
		}
		if digest != "" {
			asset["digest"] = "sha256:" + digest
		}
		assets := []any{asset}
		if iface > 0 {
			assets = append(assets, map[string]any{"id": 8, "name": "manifest.json", "browser_download_url": "https://github.com/download/manifest.json"})
		}
		_ = json.NewEncoder(w).Encode([]any{map[string]any{"tag_name": "v1", "prerelease": false, "assets": assets}})
	case r.URL.Path == "/download/manifest.json" && mstatus != 0:
		http.Error(w, "no manifest", mstatus)
	case r.URL.Path == "/download/manifest.json":
		_ = json.NewEncoder(w).Encode(map[string]any{"interface": iface})
	case strings.HasPrefix(r.URL.Path, "/download/"):
		_, _ = w.Write(s.zip)
	default:
		http.NotFound(w, r)
	}
}

type rewrite struct {
	srv  *httptest.Server
	next http.RoundTripper
}

func (rw rewrite) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.Header.Set("X-Original-Host", req.URL.Host)
	r.URL.Scheme, r.URL.Host = "http", strings.TrimPrefix(rw.srv.URL, "http://")
	return rw.next.RoundTrip(r)
}

// Zip is an archive of the files, a path to its content.
func Zip(files map[string]string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			panic(err)
		}
		_, _ = w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		panic(err)
	}
	return buf.Bytes()
}
