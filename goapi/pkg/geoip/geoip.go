// Package geoip places an IP address with the MaxMind database the Python and
// TypeScript launchers use, as python/src/camoufox/geolocation.py does. The
// three launchers share one cache directory, so a database any of them
// downloaded serves all of them.
package geoip

import (
	"archive/zip"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lang315/camoufox/goapi/internal/cachedir"
	"github.com/lang315/camoufox/goapi/internal/errs"
	"github.com/oschwald/maxminddb-golang"
)

const (
	// A database whose data was built longer ago than updateDays is refreshed,
	// but at most once per recheckDays; a build older than frozenDays right
	// after a download means its source stopped publishing.
	updateDays  = 8
	recheckDays = 1
	frozenDays  = 30
	day         = 24 * time.Hour
)

// Source is one entry of repos.yml's geoip list.
type Source struct {
	Name       string              `json:"name"`
	Extract    bool                `json:"extract"`
	Deprecated bool                `json:"deprecated"`
	URLs       map[string][]string `json:"urls"`
	Paths      map[string]string   `json:"paths"`
}

// Catalog is repos.yml's geoip list and default source.
type Catalog struct {
	Default string   `json:"default"`
	Sources []Source `json:"geoip"`
}

// rawSources is generated from python/src/camoufox/repos.yml and checked by
// ci/tests/test_goapi_geoip_sources.py.
//
//go:embed data/sources.json
var rawSources []byte

var catalog = func() Catalog {
	var c Catalog
	if err := json.Unmarshal(rawSources, &c); err != nil {
		panic(err) // part of the build, checked by its drift test
	}
	return c
}()

// ErrUnknownLocation is the database holding no record for the address.
var ErrUnknownLocation = errs.Tag(errs.UnknownIPLocation, errors.New("geoip: IP not found in database"))

// Place is where an address is.
type Place struct {
	Country   string // ISO 3166 code, upper case
	Latitude  float64
	Longitude float64
	Timezone  string
}

// readTimeout bounds each wait for a download, the response and then every next
// piece of it, as pkgman.py's READ_TIMEOUT_S does; not the whole download. A
// variable so tests need not wait that long.
var readTimeout = 30 * time.Second

// A Warning is one the launch prints; the caller owns the text, which lives in warnings.yml.
type Warning struct {
	Kind    Kind
	Name    string // the source
	Default string // Deprecated: the source to use instead
	Days    int    // Frozen, RefreshFailed: how old the database's data is
	Err     string // RefreshFailed: why
}

// Kind is the warnings.yml key of a Warning.
type Kind string

const (
	Deprecated Kind = "geoip_deprecated"
	Frozen     Kind = "geoip_frozen"

	RefreshFailed Kind = "geoip_refresh_failed"
)

// cacheDir is a variable so tests keep the real cache out of reach.
var cacheDir = cachedir.User

func (c Catalog) named(name string) (Source, bool) {
	for _, s := range c.Sources {
		if strings.EqualFold(s.Name, name) {
			return s, true
		}
	}
	return Source{}, false
}

// notFound is _get_geoip_config_by_name's ValueError for a name the catalog
// lacks, with its text: the available names print as a Python list.
func (c Catalog) notFound(name string) error {
	names := make([]string, len(c.Sources))
	for i, s := range c.Sources {
		names[i] = "'" + s.Name + "'"
	}
	return fmt.Errorf("GeoIP database '%s' not found. Available: [%s]", name, strings.Join(names, ", "))
}

// activeSource is load_geoip_config: the source config.yml names, or the
// default. The file is Python's own dump, so only its name and explicit keys
// are read. A deprecated source the user did not pick explicitly gives way to
// the default; a name the catalog lacks fails, as it does in Python.
func activeSource(dir string) (Source, error) {
	name, explicit := "", false
	if b, err := os.ReadFile(filepath.Join(dir, "geoip", "config.yml")); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			key, val, _ := strings.Cut(line, ":")
			val = strings.TrimSpace(val)
			if len(val) >= 2 && (val[0] == '\'' || val[0] == '"') && val[len(val)-1] == val[0] {
				val = val[1 : len(val)-1]
			}
			switch strings.TrimSpace(key) {
			case "name":
				name = val
			case "explicit":
				explicit = val == "true"
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return Source{}, fmt.Errorf("geoip: read config: %w", err)
	}
	def, ok := catalog.named(catalog.Default)
	if !ok {
		return Source{}, fmt.Errorf("geoip: default source %q is not in the catalog", catalog.Default)
	}
	if name == "" {
		return def, nil
	}
	s, known := catalog.named(name)
	switch {
	case !known:
		return Source{}, catalog.notFound(name)
	case s.Deprecated && !explicit:
		return def, nil
	}
	return s, nil
}

func mmdbPath(dir string, s Source, ipVersion string) string {
	name := strings.ToLower(s.Name)
	if _, ok := s.URLs["combined"]; ok {
		return filepath.Join(dir, "geoip", "mmdb", name+"-combined.mmdb")
	}
	return filepath.Join(dir, "geoip", "mmdb", name+"-"+ipVersion+".mmdb")
}

// ActiveDatabase is the active source's name and the file its database is in,
// for the cache directory at dir, which may not hold the file yet. The error is
// load_geoip_config's: a source the user chose and the catalog no longer has.
func ActiveDatabase(dir string) (name, path string, err error) {
	s, err := activeSource(dir)
	if err != nil {
		return "", "", err
	}
	return s.Name, mmdbPath(dir, s, "ipv4"), nil
}

// buildAge is the time since the database's data was built, from its metadata.
func buildAge(path string) (time.Duration, error) {
	r, err := maxminddb.Open(path)
	if err != nil {
		return 0, err
	}
	defer r.Close()
	return time.Since(time.Unix(int64(r.Metadata.BuildEpoch), 0)), nil
}

// needsUpdate is needs_update: the data was built over updateDays ago and the
// file was last downloaded over recheckDays ago. It reads the build date, not
// the file's age, so a source that keeps serving an old build is noticed.
func needsUpdate(dir string, s Source) bool {
	path := mmdbPath(dir, s, "ipv4")
	st, err := os.Stat(path)
	if err != nil {
		return true
	}
	if time.Since(st.ModTime()) < recheckDays*day {
		return false
	}
	age, err := buildAge(path)
	return err != nil || age > updateDays*day
}

// Locate places ip with the active source's database, downloading it first
// when it is missing or stale. The warnings are for the caller to print.
func Locate(ctx context.Context, ip string) (*Place, []Warning, error) {
	return LocateIn(ctx, ip, "")
}

// LocateIn is Locate with the database named db (any case) in place of the
// active one, as get_geolocation's geoip_db does: it does not become the active
// one, and a deprecated one is used as named. An empty db is the active one.
func LocateIn(ctx context.Context, ip, db string) (*Place, []Warning, error) {
	addr := net.ParseIP(ip)
	if addr == nil {
		return nil, nil, errs.Tag(errs.InvalidIP, fmt.Errorf("geoip: %q is not an IP address", ip))
	}
	ipVersion := "ipv6"
	if addr.To4() != nil {
		ipVersion = "ipv4"
	}
	dir, err := cacheDir()
	if err != nil {
		return nil, nil, fmt.Errorf("geoip: %w", err)
	}
	var src Source
	if db == "" {
		src, err = activeSource(dir)
	} else if named, ok := catalog.named(db); ok {
		src = named
	} else {
		err = catalog.notFound(db)
	}
	if err != nil {
		return nil, nil, err
	}
	var warns []Warning
	if src.Deprecated {
		warns = append(warns, Warning{Kind: Deprecated, Name: src.Name, Default: catalog.Default})
	}
	path := mmdbPath(dir, src, ipVersion)
	var fetched []Warning
	if _, statErr := os.Stat(path); statErr != nil {
		fetched, err = download(ctx, dir, src)
	} else if needsUpdate(dir, src) {
		fetched, err = refresh(ctx, dir, src, path)
	}
	if err != nil {
		return nil, nil, err
	}
	warns = append(warns, fetched...)
	place, err := lookup(path, addr, src.Paths)
	return place, warns, err
}

func lookup(path string, ip net.IP, paths map[string]string) (*Place, error) {
	r, err := maxminddb.Open(path)
	if err != nil {
		return nil, fmt.Errorf("geoip: open %s: %w", path, err)
	}
	defer r.Close()
	var rec map[string]any
	if err := r.Lookup(ip, &rec); err != nil {
		return nil, fmt.Errorf("geoip: look up %s: %w", ip, err)
	}
	if len(rec) == 0 {
		return nil, fmt.Errorf("%w: %s", ErrUnknownLocation, ip)
	}
	iso, ok1 := find(rec, paths["iso_code"]).(string)
	lon, ok2 := find(rec, paths["longitude"]).(float64)
	lat, ok3 := find(rec, paths["latitude"]).(float64)
	tz, ok4 := find(rec, paths["timezone"]).(string)
	if !ok1 || !ok2 || !ok3 || !ok4 {
		return nil, fmt.Errorf("%w: %s has no country, position and timezone in the database", ErrUnknownLocation, ip)
	}
	return &Place{Country: strings.ToUpper(iso), Latitude: lat, Longitude: lon, Timezone: tz}, nil
}

// find resolves a dotted path in a decoded record.
func find(rec map[string]any, path string) any {
	var v any = rec
	for _, part := range strings.Split(path, ".") {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[part]
	}
	return v
}

// refresh is geolocation.py _refresh: it downloads a newer database, and when
// that fails while the one at path still reads, keeps that one with a warning
// and tries the source again in a day. A caller that gave up gets the error.
func refresh(ctx context.Context, dir string, s Source, path string) ([]Warning, error) {
	warns, err := download(ctx, dir, s)
	if err == nil {
		return warns, nil
	}
	age, unreadable := buildAge(path)
	if unreadable != nil || ctx.Err() != nil {
		return nil, err
	}
	// needsUpdate throttles on this file's mtime.
	now := time.Now()
	if touch := os.Chtimes(mmdbPath(dir, s, "ipv4"), now, now); touch != nil && !errors.Is(touch, os.ErrNotExist) {
		return nil, fmt.Errorf("geoip: %w", touch)
	}
	return []Warning{{Kind: RefreshFailed, Name: s.Name, Days: int(age / day), Err: err.Error()}}, nil
}

// download is download_mmdb: every database of the source, each from the first
// of its URLs that works. A fresh build older than frozenDays is returned as a warning.
func download(ctx context.Context, dir string, s Source) ([]Warning, error) {
	if err := os.MkdirAll(filepath.Join(dir, "geoip", "mmdb"), 0o755); err != nil {
		return nil, fmt.Errorf("geoip: %w", err)
	}
	var warns []Warning
	for ipVersion, urls := range s.URLs {
		dest := mmdbPath(dir, s, ipVersion)
		var last error
		for _, url := range urls {
			if last = fetch(ctx, url, dest, s.Extract); last == nil {
				break
			}
		}
		if last != nil {
			return nil, fmt.Errorf("geoip: download %s (%s): %w", s.Name, ipVersion, last)
		}
		// The mtime is when we last checked, which needsUpdate throttles on.
		now := time.Now()
		if err := os.Chtimes(dest, now, now); err != nil {
			return nil, fmt.Errorf("geoip: %w", err)
		}
		if age, err := buildAge(dest); err == nil && age > frozenDays*day {
			warns = append(warns, Warning{Kind: Frozen, Name: s.Name, Days: int(age / day)})
		}
	}
	return warns, nil
}

// fetch writes the database at url to dest atomically: through a temp file
// beside it, so a concurrent launch never reads a half-written one. Python's
// webdl uses no proxy, and neither does this. A file that does not open as a
// database (an error page, or one cut short) never replaces dest.
func fetch(ctx context.Context, url, dest string, extract bool) (err error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stall := time.AfterFunc(readTimeout, func() {
		cancel(fmt.Errorf("%s: no data for %v", url, readTimeout))
	})
	defer stall.Stop()
	defer func() {
		// The transport says only "context canceled".
		if err != nil && ctx.Err() != nil {
			err = context.Cause(ctx)
		}
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: status %d", url, resp.StatusCode)
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), fmt.Sprintf(".%s.%d.*.tmp", filepath.Base(dest), os.Getpid()))
	if err != nil {
		return err
	}
	defer func() {
		tmp.Close()
		os.Remove(tmp.Name())
	}()
	stall.Stop()
	if _, err := io.Copy(tmp, stallReader{resp.Body, stall}); err != nil {
		return err
	}
	if extract {
		if err := extractFirstMMDB(tmp); err != nil {
			return err
		}
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if _, err := buildAge(tmp.Name()); err != nil {
		return fmt.Errorf("%s: not a database: %w", url, err)
	}
	return os.Rename(tmp.Name(), dest)
}

// stallReader arms stall only while the next piece of r is awaited: the time
// the disk takes is not the server's silence.
type stallReader struct {
	r     io.Reader
	stall *time.Timer
}

func (s stallReader) Read(p []byte) (int, error) {
	s.stall.Reset(readTimeout)
	defer s.stall.Stop()
	return s.r.Read(p)
}

// extractFirstMMDB replaces the zip in f with its first *.mmdb.
func extractFirstMMDB(f *os.File) error {
	st, err := f.Stat()
	if err != nil {
		return err
	}
	zr, err := zip.NewReader(f, st.Size())
	if err != nil {
		return err
	}
	for _, e := range zr.File {
		if !strings.HasSuffix(e.Name, ".mmdb") {
			continue
		}
		rc, err := e.Open()
		if err != nil {
			return err
		}
		defer rc.Close()
		out, err := os.CreateTemp(filepath.Dir(f.Name()), ".extract.*.tmp")
		if err != nil {
			return err
		}
		defer os.Remove(out.Name())
		defer out.Close()
		if _, err := io.Copy(out, rc); err != nil {
			return err
		}
		if _, err := out.Seek(0, io.SeekStart); err != nil {
			return err
		}
		if err := f.Truncate(0); err != nil {
			return err
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return err
		}
		_, err = io.Copy(f, out)
		return err
	}
	return errors.New("no .mmdb file found in archive")
}
