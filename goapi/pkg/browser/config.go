package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/lang315/camoufox/goapi/internal/filelock"
)

const configFile = "config.json"

// userConfig is config.json, multiversion.load_config: the user's choice of build.
// It is an open map, because the file is shared with the Python and TypeScript
// launchers and a key this library does not read is theirs to keep. The keys
// it reads are `channel`, `pinned`, `pinned_sha` and `active_version`.
type userConfig map[string]any

// loadConfig reads config.json from the cache. A missing file, or one that is
// not a JSON object, is an empty config, as in Python. A file that cannot be
// read is an error: taken for empty, it would drop the user's choice.
func loadConfig(ctx context.Context, cache string) (userConfig, error) {
	return parseConfig(filepath.Join(cache, configFile), func(path string) ([]byte, error) { return readSettled(ctx, path) })
}

func parseConfig(path string, read func(string) ([]byte, error)) (userConfig, error) {
	deadline := time.Now().Add(halfWrittenWait)
	for {
		data, err := read(path)
		if errors.Is(err, fs.ErrNotExist) {
			// The TypeScript launcher replaces the file without the lock, so
			// the moment without one can show under the lock too. A cache with
			// no flag was never used: a first launch does not wait.
			_, flagErr := os.Stat(filepath.Join(filepath.Dir(path), compatFlag))
			if !replaceShowsNoFile || flagErr != nil || time.Now().After(deadline) {
				return userConfig{}, nil
			}
			time.Sleep(pollEvery)
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("browser: read config.json: %w", err)
		}
		m, ok := parseJSONObject(data)
		// A Python or TypeScript launcher from before #858 writes the file in
		// place, so one that does not parse may be half written.
		if ok || time.Now().After(deadline) {
			return m, nil
		}
		time.Sleep(pollEvery)
	}
}

// str is the string at key, "" when it is missing, null or not a string:
// Python tests these keys for truth.
func (c userConfig) str(key string) string {
	s, _ := c[key].(string)
	return s
}

// channel is the channel config.json follows, or the default repository's
// stable one (multiversion.get_default_channel).
func (c userConfig) channel() (string, error) {
	if channel := c.str("channel"); channel != "" {
		return channel, nil
	}
	return defaultChannel()
}

// updateConfig is multiversion.load_config, an edit and save_config, under the
// cache's lock, so no other goapi process changes the file in between. edit
// returns whether there is something to save. It runs under the lock: it must
// not lock again, download or ask.
func updateConfig(ctx context.Context, cache string, out io.Writer, edit func(userConfig) bool) error {
	return locked(ctx, cache, out, func() error {
		cfg, err := parseConfig(filepath.Join(cache, configFile), readFile)
		if err != nil || !edit(cfg) {
			return err
		}
		return saveJSONObject(cache, configFile, cfg)
	})
}

const (
	cacheLock = ".config.lock"
	pollEvery = 10 * time.Millisecond
	// lockWait bounds the wait for a holder that is stopped; one that runs
	// lets go in milliseconds.
	lockWait = 10 * time.Second
	// refusedWait bounds the wait for a file another process has open (Windows).
	refusedWait = 2 * time.Second
)

// Tests replace these.
var (
	// halfWrittenWait bounds the wait for a config.json that does not parse, or
	// is missing in a cache that is in use (Windows). Python waits as long.
	halfWrittenWait = 250 * time.Millisecond
	lockFile        = filelock.Lock
	// replaceShowsNoFile is whether a rename over a file leaves a moment without one.
	replaceShowsNoFile = runtime.GOOS == "windows"
)

// locked runs write while this process holds the lock on the cache's JSON
// files. On a filesystem without locks it runs without one and warns on out: a
// launch there worked before the lock existed.
func locked(ctx context.Context, cache string, out io.Writer, write func() error) error {
	if err := os.MkdirAll(cache, 0o755); err != nil {
		return fmt.Errorf("browser: %w", err)
	}
	if err := touchFlag(cache); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, lockWait)
	defer cancel()
	path := filepath.Join(cache, cacheLock)
	unlock, err := lockFile(ctx, path)
	switch {
	case errors.Is(err, errors.ErrUnsupported):
		fmt.Fprintf(out, "camoufox: warning: the filesystem of %s has no file locks; two launches at once can lose a change to config.json.\n", cache)
	case err != nil:
		return fmt.Errorf("browser: %w", err)
	default:
		defer unlock()
	}
	return write()
}

// waitWhileRefused repeats op while Windows refuses it because another process
// has the file open. The lock cannot prevent that: readers take none, and the
// TypeScript launcher has none to take. None of them lets a rename replace a
// file it has open.
func waitWhileRefused(op func() error) error {
	deadline := time.Now().Add(refusedWait)
	for {
		err := op()
		// ERROR_SHARING_VIOLATION is 32; ERROR_ACCESS_DENIED is fs.ErrPermission.
		refused := runtime.GOOS == "windows" && (errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.Errno(32)))
		if !refused || time.Now().After(deadline) {
			return err
		}
		time.Sleep(pollEvery)
	}
}

func readFile(path string) (data []byte, err error) {
	err = waitWhileRefused(func() error {
		data, err = os.ReadFile(path)
		return err
	})
	return data, err
}

// readSettled is readFile for a reader without the cache's lock. Windows shows
// no file for a moment while a rename replaces it, so when goapi has written in
// this cache, "not found" is checked again under the lock.
func readSettled(ctx context.Context, path string) ([]byte, error) {
	data, err := readFile(path)
	lock := filepath.Join(filepath.Dir(path), cacheLock)
	if _, statErr := os.Stat(lock); !errors.Is(err, fs.ErrNotExist) || statErr != nil {
		return data, err
	}
	ctx, cancel := context.WithTimeout(ctx, lockWait)
	defer cancel()
	unlock, lockErr := lockFile(ctx, lock)
	if lockErr != nil && ctx.Err() != nil {
		return nil, lockErr
	}
	if lockErr != nil { // no locks here, or not for this user: "not found" stands
		return data, err
	}
	defer unlock()
	return readFile(path)
}

// parseJSONObject reads a JSON object, keeping numbers as written. Any other
// value is an empty object; ok is false for data that is not JSON.
func parseJSONObject(data []byte) (m map[string]any, ok bool) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	err := dec.Decode(&v)
	if m, _ = v.(map[string]any); m == nil {
		m = map[string]any{}
	}
	return m, err == nil
}

// saveJSONObject writes m as orjson's OPT_INDENT_2 does, through a rename so a
// reader sees the whole file or the one before. The caller holds the
// cache's lock.
func saveJSONObject(cache, name string, m any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return fmt.Errorf("browser: write %s: %w", name, err)
	}
	tmp, err := os.CreateTemp(cache, "."+name+"-")
	if err != nil {
		return fmt.Errorf("browser: %w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(bytes.TrimSuffix(buf.Bytes(), []byte("\n"))); err != nil {
		tmp.Close()
		return fmt.Errorf("browser: write %s: %w", name, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("browser: %w", err)
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return fmt.Errorf("browser: %w", err)
	}
	if err := waitWhileRefused(func() error { return os.Rename(tmp.Name(), filepath.Join(cache, name)) }); err != nil {
		return fmt.Errorf("browser: write %s: %w", name, err)
	}
	return nil
}

// touchFlag writes the compatibility flag, before anything else that goes into
// the cache: Python and TypeScript delete a cache that holds data and no flag.
// A flag that is there is enough, and may be another user's.
func touchFlag(cache string) error {
	if _, err := os.Stat(filepath.Join(cache, compatFlag)); err == nil {
		return nil
	}
	f, err := os.OpenFile(filepath.Join(cache, compatFlag), os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("browser: %w", err)
	}
	return f.Close()
}
