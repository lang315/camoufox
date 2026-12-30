package browser

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/internal/filelock"
	"github.com/lang315/camoufox/goapi/internal/scratchcache"
)

// Launches that fetch at once end with the build and a config.json that names
// it. On Windows a rename over a file another launch has open is refused
// (#840); many calls over several rounds make that all but certain to show.
func TestEnsureSurvivesManyConcurrentFetches(t *testing.T) {
	gh, _ := serveBuild(t)
	for range 25 {
		cache := scratchcache.Isolate(t)
		var wg sync.WaitGroup
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := Ensure(context.Background(), &bytes.Buffer{}); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
		if got, want := config(t, cache).str("active_version"), "browsers/lang315/156.0.1-beta.33-"+gh.Digest[:8]; got != want {
			t.Errorf("active_version = %q, want %q", got, want)
		}
		if t.Failed() {
			return
		}
	}
}

// A choice the user makes stays in config.json, with a key goapi does not know,
// while other launches read the file and record the build they run: neither a
// stale copy nor a read refused during the write is saved over it (#840).
func TestAChoiceSurvivesConcurrentLaunches(t *testing.T) {
	cache := scratchcache.Isolate(t)
	writeInstall(t, cache, "lang315", "156.0.1-beta.33", "156.0.1", "beta.33")
	dir := filepath.Join(cache, "browsers", "lang315", "156.0.1-beta.33")
	if err := os.WriteFile(filepath.Join(cache, configFile), []byte(`{"geoip": "kept", "channel": "lang315/stable"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	var wg sync.WaitGroup
	for _, launch := range []func() error{
		func() error { return setActive(context.Background(), cache, nil, dir, io.Discard) },
		func() error { _, err := activePath(context.Background(), cache, nil, io.Discard); return err },
	} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-done:
					return
				default:
				}
				if err := launch(); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	env := &Env{Cache: cache, Out: io.Discard}
	for i := range 300 {
		channelType := []string{"stable", "prerelease"}[i%2]
		if err := env.setChannel("lang315", channelType); err != nil {
			t.Error(err)
			break
		}
		cfg := config(t, cache)
		if cfg.str("channel") != "lang315/"+channelType || cfg.str("geoip") != "kept" {
			t.Errorf("config.json after `set lang315/%s` number %d: %v", channelType, i, cfg)
			break
		}
	}
	close(done)
	wg.Wait()
}

// A config.json that cannot be read is an error, never "the user chose
// nothing": a launch would run another build, and an update would drop the choice.
func TestAnUnreadableConfigIsAnError(t *testing.T) {
	cache := scratchcache.Isolate(t)
	writeInstall(t, cache, "lang315", "156.0.1-beta.33", "156.0.1", "beta.33")
	if err := os.MkdirAll(filepath.Join(cache, configFile), 0o755); err != nil { // every read of a directory fails
		t.Fatal(err)
	}
	if dir, err := activePath(context.Background(), cache, nil, io.Discard); err == nil || !strings.Contains(err.Error(), "read config.json") {
		t.Errorf("activePath: %q, %v, want a read error", dir, err)
	}
	if err := setActive(context.Background(), cache, nil, "x", io.Discard); err == nil || !strings.Contains(err.Error(), "read config.json") {
		t.Errorf("setActive: %v, want a read error", err)
	}
}

// Windows shows no file for a moment while a rename replaces it. A reader takes
// "not found" for an answer only when no other launch holds the lock.
func TestAFileMissingDuringAWriteIsReadAgain(t *testing.T) {
	cache := scratchcache.Isolate(t)
	if err := os.MkdirAll(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	unlock, err := filelock.TryLock(filepath.Join(cache, cacheLock)) // a writer, before its file is there
	if err != nil {
		t.Fatal(err)
	}
	channel, synced := make(chan string), make(chan bool)
	go func() {
		cfg, err := loadConfig(context.Background(), cache)
		if err != nil {
			t.Error(err)
		}
		channel <- cfg.str("channel")
	}()
	go func() { synced <- repoCacheExists(cache) && len(loadRepoCache(cache).Repos) == 1 }()
	time.Sleep(50 * time.Millisecond)
	for name, data := range map[string]string{configFile: `{"channel": "lang315/stable"}`, repoCacheFile: `{"repos": [{"name": "lang315"}]}`} {
		if err := os.WriteFile(filepath.Join(cache, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	unlock()
	if got := <-channel; got != "lang315/stable" {
		t.Errorf("channel = %q, want the one being written", got)
	}
	if !<-synced {
		t.Error("the repo cache being written was not found")
	}
}

// The TypeScript launcher replaces config.json without the lock, so on Windows
// the file can be missing under the lock too. A cache with the flag is in use,
// and there a missing file is looked for again.
func TestAFileMissingWithoutTheLockIsReadAgain(t *testing.T) {
	old := replaceShowsNoFile
	replaceShowsNoFile = true
	t.Cleanup(func() { replaceShowsNoFile = old })
	for name, use := range map[string]func(cache string) error{
		"read": func(cache string) error { _, err := loadConfig(context.Background(), cache); return err },
		"change": func(cache string) error {
			return setActive(context.Background(), cache, nil, filepath.Join("lang315", "x"), io.Discard)
		},
	} {
		t.Run(name, func(t *testing.T) {
			cache := scratchcache.Isolate(t)
			if err := os.MkdirAll(cache, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := touchFlag(cache); err != nil {
				t.Fatal(err)
			}
			var got userConfig
			done := make(chan error)
			go func() {
				err := use(cache)
				if err == nil {
					got, err = loadConfig(context.Background(), cache)
				}
				done <- err
			}()
			time.Sleep(halfWrittenWait / 5)
			// Whole at once, as a rename leaves it.
			tmp := filepath.Join(cache, "tmp")
			if err := os.WriteFile(tmp, []byte(`{"channel": "lang315/stable"}`), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(cache, configFile)); err == nil {
				t.Error("the missing file was taken for an empty one and written")
			}
			if err := os.Rename(tmp, filepath.Join(cache, configFile)); err != nil {
				t.Fatal(err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if got.str("channel") != "lang315/stable" {
				t.Errorf("config = %v, want the channel kept", got)
			}
		})
	}
	t.Run("no flag, no wait", func(t *testing.T) {
		wait := halfWrittenWait
		halfWrittenWait = time.Minute
		t.Cleanup(func() { halfWrittenWait = wait })
		start := time.Now()
		if cfg := config(t, scratchcache.Isolate(t)); len(cfg) != 0 || time.Since(start) > 30*time.Second {
			t.Errorf("config = %v after %s, want none at once", cfg, time.Since(start))
		}
	})
}

// Without a config.json a read is an empty config: it creates nothing in a new
// cache, and needs no write in one the user cannot write.
func TestAMissingConfigIsEmpty(t *testing.T) {
	cache := scratchcache.Isolate(t)
	if cfg := config(t, cache); len(cfg) != 0 {
		t.Errorf("config = %v, want none", cfg)
	}
	if _, err := os.Stat(cache); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a read created the cache folder (%v)", err)
	}
	if err := os.MkdirAll(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	denyWrites(t, cache)
	if cfg := config(t, cache); len(cfg) != 0 {
		t.Errorf("config = %v, want none", cfg)
	}
}

// Python and Node write config.json in place: a read that meets half of it
// waits for the rest. A file that stays broken is empty, as in Python, and the
// next change replaces it.
func TestAHalfWrittenConfigIsReadAgain(t *testing.T) {
	cache := scratchcache.Isolate(t)
	path := filepath.Join(cache, configFile)
	write := func(s string) {
		t.Helper()
		if err := os.MkdirAll(cache, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	set := func() error {
		return setActive(context.Background(), cache, nil, filepath.Join("lang315", "x"), io.Discard)
	}

	write(`{"channel": "lang3`)
	done := make(chan error)
	go func() { done <- set() }()
	time.Sleep(halfWrittenWait / 5)
	write(`{"channel": "lang315/stable"}`)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if cfg := config(t, cache); cfg.str("channel") != "lang315/stable" || cfg.str("active_version") != "browsers/lang315/x" {
		t.Errorf("config.json = %v, want the channel kept and the build recorded", cfg)
	}

	write(`{"channel": "lang3`)
	if err := set(); err != nil {
		t.Fatal(err)
	}
	if cfg := config(t, cache); len(cfg) != 1 || cfg.str("active_version") != "browsers/lang315/x" {
		t.Errorf("config.json = %v, want the broken file replaced", cfg)
	}
}

// A cache the user cannot write still launches the install it names, and a
// change to it fails with the reason, without a wait.
func TestAReadOnlyCacheStillLaunches(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a read-only folder")
	}
	cache := scratchcache.Isolate(t)
	exe := writeInstall(t, cache, "lang315", "156.0.1-beta.33", "156.0.1", "beta.33")
	if err := os.WriteFile(filepath.Join(cache, configFile), []byte(`{"active_version": "browsers/lang315/156.0.1-beta.33"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := touchFlag(cache); err != nil { // as every cache in use has
		t.Fatal(err)
	}
	denyWrites(t, cache)

	if got, err := ensure(t, &bytes.Buffer{}); err != nil || got != exe {
		t.Errorf("Ensure: %q, %v, want %s", got, err, exe)
	}
	start := time.Now()
	err := setActive(context.Background(), cache, nil, "x", io.Discard)
	if !errors.Is(err, fs.ErrPermission) || !strings.Contains(err.Error(), cacheLock) {
		t.Errorf("setActive: %v, want a permission error that names %s", err, cacheLock)
	}
	if d := time.Since(start); d > refusedWait {
		t.Errorf("setActive took %s to fail", d)
	}
}

// Removing a build that is not the active one changes no config.json, so it
// needs no lock and works in a cache folder the user cannot write.
func TestRemovingAnInactiveBuildNeedsNoLock(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a read-only folder")
	}
	cache := scratchcache.Isolate(t)
	writeInstall(t, cache, "lang315", "156.0.1-beta.33", "156.0.1", "beta.33")
	writeInstall(t, cache, "lang315", "150.0.1-beta.22", "150.0.1", "beta.22")
	if err := os.WriteFile(filepath.Join(cache, configFile), []byte(`{"active_version": "browsers/lang315/156.0.1-beta.33"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	denyWrites(t, cache)
	env := &Env{Cache: cache, Out: io.Discard}
	if err := env.Remove("150.0.1-beta.22", true); err != nil {
		t.Error(err)
	}
	if found := listInstalled(cache, nil, nil); len(found) != 1 || found[0].Build != "beta.33" {
		t.Errorf("installs left: %v, want beta.33", found)
	}
}

// chooseBeforeTheLock has another launch save cfg just before the next change
// gets the lock, after that change took its first look.
func chooseBeforeTheLock(t *testing.T, cache, cfg string) {
	t.Helper()
	old := lockFile
	t.Cleanup(func() { lockFile = old })
	lockFile = func(ctx context.Context, path string) (func(), error) {
		if err := os.WriteFile(filepath.Join(cache, configFile), []byte(cfg), 0o644); err != nil {
			t.Error(err)
		}
		return old(ctx, path)
	}
}

// A change decided on a first look without the lock is decided again under it.
func TestAChoiceMadeBeforeTheLockWins(t *testing.T) {
	const chosen = `{"channel": "lang315/stable", "active_version": "browsers/lang315/150.0.1-beta.22"}`
	setup := func(t *testing.T) (cache, older, newer string) {
		cache = scratchcache.Isolate(t)
		writeInstall(t, cache, "lang315", "150.0.1-beta.22", "150.0.1", "beta.22")
		writeInstall(t, cache, "lang315", "156.0.1-beta.33", "156.0.1", "beta.33")
		dir := filepath.Join(cache, "browsers", "lang315")
		chooseBeforeTheLock(t, cache, chosen)
		return cache, filepath.Join(dir, "150.0.1-beta.22"), filepath.Join(dir, "156.0.1-beta.33")
	}
	check := func(t *testing.T, cache string) {
		t.Helper()
		if data, err := os.ReadFile(filepath.Join(cache, configFile)); err != nil || string(data) != chosen {
			t.Errorf("config.json = %s (%v), want the choice kept", data, err)
		}
	}
	t.Run("launch", func(t *testing.T) {
		cache, older, _ := setup(t)
		if dir, err := activePath(context.Background(), cache, nil, io.Discard); err != nil || dir != older {
			t.Errorf("activePath = %q, %v, want the chosen %s", dir, err, older)
		}
		check(t, cache)
	})
	t.Run("already installed", func(t *testing.T) {
		cache, _, newer := setup(t)
		b := Build{RepoName: "lang315", Version: "156.0.1", Build: "beta.33"}
		if err := alreadyInstalled(context.Background(), cache, nil, b, newer, io.Discard); err != nil {
			t.Fatal(err)
		}
		check(t, cache)
	})
}

// The flag is in the cache before the lock file: Python and TypeScript delete a
// folder that holds one and not the other (#860).
func TestTheFlagIsThereBeforeTheLock(t *testing.T) {
	cache := scratchcache.Isolate(t)
	old := lockFile
	t.Cleanup(func() { lockFile = old })
	lockFile = func(ctx context.Context, path string) (func(), error) {
		if _, err := os.Stat(filepath.Join(cache, compatFlag)); err != nil {
			t.Errorf("no compatibility flag before the lock: %v", err)
		}
		return old(ctx, path)
	}
	if err := setActive(context.Background(), cache, nil, "x", io.Discard); err != nil {
		t.Fatal(err)
	}
}

// A flag another user owns is enough: the launch must not need to write it.
func TestAFlagTheUserCannotWriteIsEnough(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a read-only file")
	}
	cache := scratchcache.Isolate(t)
	if err := os.MkdirAll(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	flag := filepath.Join(cache, compatFlag)
	if err := os.WriteFile(flag, nil, 0o400); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(flag, 0o644) })
	if err := setActive(context.Background(), cache, nil, "x", io.Discard); err != nil {
		t.Error(err)
	}
}

func denyWrites(t *testing.T, dir string) {
	t.Helper()
	if runtime.GOOS != "windows" {
		if err := os.Chmod(dir, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(dir, 0o755) })
		return
	}
	icacls := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("icacls", append([]string{dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("icacls %v: %v\n%s", args, err, out)
		}
	}
	icacls("/deny", "*S-1-1-0:(WD,AD)") // Everyone: create files, create folders
	t.Cleanup(func() { icacls("/remove:d", "*S-1-1-0") })
}

// Windows refuses to replace a read-only file with the same error as one that is
// open: the wait for the second ends, with the error.
func TestARefusedRenameEnds(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows refuses a rename over a read-only file")
	}
	cache := scratchcache.Isolate(t)
	if err := os.MkdirAll(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cache, configFile)
	if err := os.WriteFile(path, []byte("{}"), 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(path, 0o644) })
	start := time.Now()
	err := setActive(context.Background(), cache, nil, "x", io.Discard)
	if !errors.Is(err, fs.ErrPermission) || !strings.Contains(err.Error(), "write config.json") {
		t.Errorf("setActive: %v, want a permission error about config.json", err)
	}
	if d := time.Since(start); d < refusedWait {
		t.Errorf("setActive gave up after %s, before the %s a reader is given", d, refusedWait)
	}
}

// The wait for another process's lock ends with the caller's context, and the
// error names the file.
func TestAHeldLockDoesNotHangAnUpdate(t *testing.T) {
	cache := scratchcache.Isolate(t)
	if err := os.MkdirAll(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cache, cacheLock)
	unlock, err := filelock.TryLock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := setActive(ctx, cache, nil, "x", io.Discard); !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), path) {
		t.Errorf("setActive: %v, want a deadline error that names %s", err, path)
	}
	// A reader waits for the lock too when there is no config.json.
	if _, err := loadConfig(ctx, cache); !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), path) {
		t.Errorf("loadConfig: %v, want a deadline error that names %s", err, path)
	}
}

// A filesystem without file locks keeps working, and says what it lacks.
func TestAFilesystemWithoutLocksWarns(t *testing.T) {
	cache := scratchcache.Isolate(t)
	old := lockFile
	t.Cleanup(func() { lockFile = old })
	lockFile = func(context.Context, string) (func(), error) { return nil, errors.ErrUnsupported }
	var out bytes.Buffer
	if err := setActive(context.Background(), cache, nil, filepath.Join("lang315", "x"), &out); err != nil {
		t.Fatal(err)
	}
	if config(t, cache).str("active_version") != "browsers/lang315/x" || !strings.Contains(out.String(), "no file locks") {
		t.Errorf("config.json = %v, output %q, want the change and a warning", config(t, cache), out.String())
	}
}

func config(t *testing.T, cache string) userConfig {
	t.Helper()
	cfg, err := loadConfig(context.Background(), cache)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}
