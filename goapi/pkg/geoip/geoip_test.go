package geoip

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func str(s string) []byte { return append([]byte{0x40 | byte(len(s))}, s...) }

func dbl(f float64) []byte {
	b := []byte{0x68, 0, 0, 0, 0, 0, 0, 0, 0}
	binary.BigEndian.PutUint64(b[1:], math.Float64bits(f))
	return b
}

// mmdb is a one-node IPv4 database (MaxMind DB format 2): addresses whose first
// bit is 0 hold one record, the rest are absent. built is its build epoch.
func mmdb(built int64) []byte {
	var b bytes.Buffer
	b.Write([]byte{0, 0, 0x11, 0, 0, 1}) // node 0: left -> data offset 0, right -> no record
	b.Write(make([]byte, 16))
	b.WriteByte(0xe2) // {country: {iso_code}, location: {...}}
	b.Write(str("country"))
	b.WriteByte(0xe1)
	b.Write(str("iso_code"))
	b.Write(str("us"))
	b.Write(str("location"))
	b.WriteByte(0xe3)
	b.Write(str("latitude"))
	b.Write(dbl(41.9))
	b.Write(str("longitude"))
	b.Write(dbl(-87.6))
	b.Write(str("time_zone"))
	b.Write(str("America/Chicago"))
	b.WriteString("\xab\xcd\xefMaxMind.com")
	b.WriteByte(0xe6)
	b.Write(str("node_count"))
	b.Write([]byte{0xc1, 1})
	b.Write(str("record_size"))
	b.Write([]byte{0xa1, 24})
	b.Write(str("ip_version"))
	b.Write([]byte{0xa1, 4})
	b.Write(str("binary_format_major_version"))
	b.Write([]byte{0xa1, 2})
	b.Write(str("database_type"))
	b.Write(str("test"))
	b.Write(str("build_epoch"))
	e := make([]byte, 8)
	binary.BigEndian.PutUint64(e, uint64(built))
	b.Write([]byte{0x08, 0x02})
	b.Write(e)
	return b.Bytes()
}

func zipped(t *testing.T, name string, data []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	f, err := w.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	f.Write(data)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// use points the package at a cache under t.TempDir and the given sources.
func use(t *testing.T, def string, sources ...Source) string {
	t.Helper()
	dir := t.TempDir()
	oldDir, oldCat := cacheDir, catalog
	cacheDir = func() (string, error) { return dir, nil }
	catalog = Catalog{Default: def, Sources: sources}
	t.Cleanup(func() { cacheDir, catalog = oldDir, oldCat })
	return dir
}

var paths = map[string]string{"iso_code": "country.iso_code", "longitude": "location.longitude", "latitude": "location.latitude", "timezone": "location.time_zone"}

func now() int64 { return time.Now().Unix() }

func writeDB(t *testing.T, dir, file string, built int64, age time.Duration) string {
	t.Helper()
	p := filepath.Join(dir, "geoip", "mmdb", file)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, mmdb(built), 0o644); err != nil {
		t.Fatal(err)
	}
	m := time.Now().Add(-age)
	if err := os.Chtimes(p, m, m); err != nil {
		t.Fatal(err)
	}
	return p
}

// A cached database places an address inside it and reports one outside it as unknown.
func TestLocateReadsTheCachedDatabase(t *testing.T) {
	dir := use(t, "Src", Source{Name: "Src", URLs: map[string][]string{"combined": {"http://127.0.0.1:1/x"}}, Paths: paths})
	writeDB(t, dir, "src-combined.mmdb", now(), 0)

	p, _, err := Locate(context.Background(), "1.2.3.4")
	if err != nil {
		t.Fatal(err)
	}
	if p.Country != "US" || p.Latitude != 41.9 || p.Longitude != -87.6 || p.Timezone != "America/Chicago" {
		t.Errorf("place %+v, want US 41.9 -87.6 America/Chicago", p)
	}
	if _, _, err := Locate(context.Background(), "200.1.1.1"); !errors.Is(err, ErrUnknownLocation) {
		t.Errorf("an address outside the database: %v, want ErrUnknownLocation", err)
	}
}

func TestActiveSourceFromConfig(t *testing.T) {
	srcs := []Source{
		{Name: "Def", URLs: map[string][]string{"combined": {"u"}}, Paths: paths},
		{Name: "Old", Deprecated: true, URLs: map[string][]string{"combined": {"u"}}, Paths: paths},
	}
	for _, c := range []struct {
		name, conf, want string
		err              bool
	}{
		{"no file", "", "Def", false},
		{"explicit deprecated", "name: Old\nexplicit: true\n", "Old", false},
		{"quoted, other case", "name: 'old'\nexplicit: true\n", "Old", false},
		{"deprecated not explicit", "name: Old\n", "Def", false},
		{"unknown not explicit", "name: Gone\n", "", true},
		{"unknown explicit", "name: Gone\nexplicit: true\n", "", true},
	} {
		dir := use(t, "Def", srcs...)
		if c.conf != "" {
			if err := os.MkdirAll(filepath.Join(dir, "geoip"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "geoip", "config.yml"), []byte(c.conf), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		s, err := activeSource(dir)
		if (err != nil) != c.err || (err == nil && s.Name != c.want) {
			t.Errorf("%s: %+v, %v; want %q, error %v", c.name, s, err, c.want, c.err)
		}
	}
}

// An explicitly chosen deprecated source is used and the launch is told.
func TestLocateWarnsOfADeprecatedSource(t *testing.T) {
	dir := use(t, "Def",
		Source{Name: "Def", URLs: map[string][]string{"combined": {"u"}}, Paths: paths},
		Source{Name: "Old", Deprecated: true, URLs: map[string][]string{"combined": {"u"}}, Paths: paths})
	os.MkdirAll(filepath.Join(dir, "geoip"), 0o755)
	os.WriteFile(filepath.Join(dir, "geoip", "config.yml"), []byte("name: Old\nexplicit: true\n"), 0o644)
	writeDB(t, dir, "old-combined.mmdb", now(), 0)

	_, warns, err := Locate(context.Background(), "1.2.3.4")
	if err != nil {
		t.Fatal(err)
	}
	if len(warns) != 1 || warns[0] != (Warning{Kind: Deprecated, Name: "Old", Default: "Def"}) {
		t.Errorf("warnings %+v, want one deprecated Old -> Def", warns)
	}
}

func TestNeedsUpdate(t *testing.T) {
	day := 24 * time.Hour
	s := Source{Name: "Src", URLs: map[string][]string{"combined": {"u"}}, Paths: paths}
	for _, c := range []struct {
		name  string
		write bool
		built time.Duration // age of the data
		age   time.Duration // age of the file
		want  bool
	}{
		{"missing", false, 0, 0, true},
		{"checked today", true, 40 * day, 2 * time.Hour, false},
		{"old data, checked days ago", true, 9 * day, 2 * day, true},
		{"fresh data, checked days ago", true, 3 * day, 2 * day, false},
	} {
		dir := use(t, "Src", s)
		if c.write {
			writeDB(t, dir, "src-combined.mmdb", time.Now().Add(-c.built).Unix(), c.age)
		}
		if got := needsUpdate(dir, s); got != c.want {
			t.Errorf("%s: needsUpdate = %v, want %v", c.name, got, c.want)
		}
	}
	// An unreadable file has no build date to trust.
	dir := use(t, "Src", s)
	p := writeDB(t, dir, "src-combined.mmdb", now(), 2*day)
	os.WriteFile(p, []byte("junk"), 0o644)
	os.Chtimes(p, time.Now().Add(-2*day), time.Now().Add(-2*day))
	if !needsUpdate(dir, s) {
		t.Error("an unreadable database: needsUpdate false, want true")
	}
}

func serve(t *testing.T, routes map[string][]byte) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// A missing database is downloaded: past a first URL that fails, out of a zip.
func TestLocateDownloadsAnExtractedArchive(t *testing.T) {
	base := serve(t, map[string][]byte{"/db.zip": zipped(t, "dir/x.mmdb", mmdb(now()))})
	dir := use(t, "Src", Source{Name: "Src", Extract: true, URLs: map[string][]string{"combined": {base + "/missing.zip", base + "/db.zip"}}, Paths: paths})

	p, warns, err := Locate(context.Background(), "1.2.3.4")
	if err != nil || len(warns) != 0 || p.Country != "US" {
		t.Fatalf("Locate = %+v, %v, %v", p, warns, err)
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "geoip", "mmdb"))
	if len(entries) != 1 || entries[0].Name() != "src-combined.mmdb" {
		t.Errorf("cache holds %v, want only src-combined.mmdb (no temp file left)", entries)
	}
}

// A source with one database per IP version is read from the one of the address's version.
func TestLocateDownloadsAPlainDatabasePerVersion(t *testing.T) {
	base := serve(t, map[string][]byte{"/v4.mmdb": mmdb(now()), "/v6.mmdb": mmdb(now())})
	dir := use(t, "Src", Source{Name: "Src", URLs: map[string][]string{"ipv4": {base + "/v4.mmdb"}, "ipv6": {base + "/v6.mmdb"}}, Paths: paths})

	if _, _, err := Locate(context.Background(), "1.2.3.4"); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"src-ipv4.mmdb", "src-ipv6.mmdb"} {
		if _, err := os.Stat(filepath.Join(dir, "geoip", "mmdb", f)); err != nil {
			t.Errorf("%s not downloaded: %v", f, err)
		}
	}
}

func TestDownloadFailsWhenEveryURLFails(t *testing.T) {
	base := serve(t, nil)
	use(t, "Src", Source{Name: "Src", URLs: map[string][]string{"combined": {base + "/a", base + "/b"}}, Paths: paths})
	_, _, err := Locate(context.Background(), "1.2.3.4")
	if err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("error %v, want the last URL's 404", err)
	}
}

// A build older than 30 days after a fresh download means the source is frozen.
func TestLocateWarnsOfAFrozenSource(t *testing.T) {
	built := time.Now().Add(-40 * 24 * time.Hour).Unix()
	base := serve(t, map[string][]byte{"/db": mmdb(built)})
	use(t, "Src", Source{Name: "Src", URLs: map[string][]string{"combined": {base + "/db"}}, Paths: paths})

	_, warns, err := Locate(context.Background(), "1.2.3.4")
	if err != nil {
		t.Fatal(err)
	}
	if len(warns) != 1 || warns[0].Kind != Frozen || warns[0].Name != "Src" || warns[0].Days < 39 || warns[0].Days > 40 {
		t.Errorf("warnings %+v, want one frozen Src of about 40 days", warns)
	}
}

// A named database is read in place of the active one, without becoming it:
// geolocation.py get_geolocation(ip, geoip_db=). A deprecated one is used, not
// redirected to the default, and warned of; a name the catalog lacks fails.
func TestLocateInReadsTheNamedDatabase(t *testing.T) {
	dir := use(t, "Def",
		Source{Name: "Def", URLs: map[string][]string{"combined": {"u"}}, Paths: paths},
		Source{Name: "Old", Deprecated: true, URLs: map[string][]string{"combined": {"u"}}, Paths: paths})
	writeDB(t, dir, "old-combined.mmdb", now(), 0) // the default's database is absent: reading it would download

	p, warns, err := LocateIn(context.Background(), "1.2.3.4", "old")
	if err != nil || p.Country != "US" {
		t.Fatalf("named database: %+v, %v; want US", p, err)
	}
	if len(warns) != 1 || warns[0] != (Warning{Kind: Deprecated, Name: "Old", Default: "Def"}) {
		t.Errorf("warnings %+v, want one deprecated Old -> Def", warns)
	}
	if _, err := os.Stat(filepath.Join(dir, "geoip", "config.yml")); !os.IsNotExist(err) {
		t.Errorf("a named database became the active one: %v", err)
	}
	const want = "GeoIP database 'Gone' not found. Available: ['Def', 'Old']" // _get_geoip_config_by_name's ValueError
	if _, _, err := LocateIn(context.Background(), "1.2.3.4", "Gone"); err == nil || err.Error() != want {
		t.Errorf("unknown database: %v, want %q", err, want)
	}
}

// staleDB is the source's database, built 20 days ago and checked 2 days ago,
// so the next lookup tries to refresh it.
func staleDB(t *testing.T, dir string) (path string, data []byte) {
	t.Helper()
	p := writeDB(t, dir, "src-combined.mmdb", time.Now().Add(-20*day).Unix(), 2*day)
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return p, data
}

func source(url string) Source {
	return Source{Name: "Src", URLs: map[string][]string{"combined": {url}}, Paths: paths}
}

// A refresh that fails keeps the local database, says how old it is, and is
// tried again in a day, not by every launch.
func TestAFailedRefreshKeepsTheLocalDatabase(t *testing.T) {
	dir := use(t, "Src", source(serve(t, nil)+"/db"))
	staleDB(t, dir)

	p, warns, err := Locate(context.Background(), "1.2.3.4")
	if err != nil || p.Country != "US" {
		t.Fatalf("Locate = %+v, %v; want the local database's US", p, err)
	}
	if len(warns) != 1 || warns[0].Kind != RefreshFailed || warns[0].Days != 20 || !strings.Contains(warns[0].Err, "404") {
		t.Errorf("warnings %+v, want one failed refresh of a 20 day old database over a 404", warns)
	}
	if needsUpdate(dir, source("")) {
		t.Error("the next launch would try the source again at once")
	}
}

func TestAFailedRefreshWithNoUsableDatabaseFails(t *testing.T) {
	dir := use(t, "Src", source(serve(t, nil)+"/db"))
	p, _ := staleDB(t, dir)
	if err := os.WriteFile(p, []byte("half a database"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * day)
	os.Chtimes(p, old, old)
	if _, _, err := Locate(context.Background(), "1.2.3.4"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("error %v, want the download's 404", err)
	}
}

// A caller that gave up is not handed the stale database instead.
func TestACancelledRefreshFails(t *testing.T) {
	dir := use(t, "Src", source(serve(t, nil)+"/db"))
	staleDB(t, dir)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := Locate(ctx, "1.2.3.4"); !errors.Is(err, context.Canceled) {
		t.Errorf("error %v, want context.Canceled", err)
	}
}

// An error page or a file cut short never replaces the database.
func TestABadDownloadNeverReplacesTheDatabase(t *testing.T) {
	for name, served := range map[string][]byte{
		"not a database": []byte("<html>Service unavailable</html>"),
		"truncated":      mmdb(now())[:30],
	} {
		t.Run(name, func(t *testing.T) {
			dir := use(t, "Src", source(serve(t, map[string][]byte{"/db": served})+"/db"))
			p, want := staleDB(t, dir)

			_, warns, err := Locate(context.Background(), "1.2.3.4")
			if got, _ := os.ReadFile(p); !bytes.Equal(got, want) {
				t.Errorf("the database was replaced by %d bytes", len(got))
			}
			if err != nil || len(warns) != 1 || warns[0].Kind != RefreshFailed {
				t.Errorf("Locate: warnings %+v, error %v; want one failed refresh", warns, err)
			}
			if tmp, _ := filepath.Glob(filepath.Join(filepath.Dir(p), ".*")); len(tmp) != 0 {
				t.Errorf("left %v behind", tmp)
			}
		})
	}
}

// pausing serves parts, waiting pause before each, then holds the connection
// open when stall is set.
func pausing(t *testing.T, pause time.Duration, stall bool, parts ...[]byte) string {
	t.Helper()
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, part := range parts {
			time.Sleep(pause)
			w.Write(part)
			w.(http.Flusher).Flush()
		}
		if stall {
			// Bounded, so a download with no timeout fails the test instead of hanging it.
			select {
			case <-done:
			case <-time.After(20 * time.Second):
			}
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(done) })
	return srv.URL + "/db"
}

func boundReads(t *testing.T, d time.Duration) {
	old := readTimeout
	readTimeout = d
	t.Cleanup(func() { readTimeout = old })
}

func TestAStalledDownloadFails(t *testing.T) {
	for name, parts := range map[string][][]byte{"no response": nil, "a body that stops": {[]byte("half")}} {
		t.Run(name, func(t *testing.T) {
			use(t, "Src", source(pausing(t, 0, true, parts...)))
			boundReads(t, 500*time.Millisecond)
			_, _, err := Locate(context.Background(), "1.2.3.4")
			if err == nil || !strings.Contains(err.Error(), "no data for 500ms") {
				t.Errorf("error %v, want no data for 500ms", err)
			}
		})
	}
}

// Twelve parts 200ms apart take longer than the bound, which is per wait.
func TestASlowDownloadThatKeepsArrivingIsNotCut(t *testing.T) {
	db := mmdb(now())
	var parts [][]byte
	for i := 0; i < 12; i++ {
		parts = append(parts, db[i*len(db)/12:(i+1)*len(db)/12])
	}
	use(t, "Src", source(pausing(t, 200*time.Millisecond, false, parts...)))
	boundReads(t, 2*time.Second)
	if _, _, err := Locate(context.Background(), "1.2.3.4"); err != nil {
		t.Error(err)
	}
}
