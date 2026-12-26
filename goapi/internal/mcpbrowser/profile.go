package mcpbrowser

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"

	"github.com/lang315/camoufox/goapi/internal/filelock"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// A --profile directory holds the browser's profile and, beside it, the
// identity that goes with its cookies.
const (
	identityFile = "identity.json"
	identityTemp = identityFile + ".tmp"
	lockName     = "camoufox-mcp.lock"
	browserDir   = "profile"
)

// identity is what makes a later run the same machine: the drawn fingerprint,
// which fonts, voices, media devices and the GPU are seeded from, and the seed
// of everything else a launch draws. The Firefox version is the running
// browser's, not the stored one.
type identity struct {
	Version     int                     `json:"version"`
	Seed        [2]uint64               `json:"seed"`
	Fingerprint fingerprint.Fingerprint `json:"fingerprint"`
}

type profile struct {
	browserDir string
	identity   identity
	unlock     func()
}

func (p *profile) close() { p.unlock() }

func (p *profile) rand() *rand.Rand {
	return rand.New(rand.NewPCG(p.identity.Seed[0], p.identity.Seed[1]))
}

// openProfile locks dir for this process and reads its identity, drawing one
// for a directory that is new or empty. osName, when set, is the OS the
// identity must be.
func openProfile(dir, osName string) (*profile, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("profile: %w", err)
	}
	path := filepath.Join(dir, identityFile)
	// Before the lock file, so a refused directory is left as it was.
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		if err := checkEmpty(dir); err != nil {
			return nil, err
		}
	}
	unlock, err := filelock.TryLock(filepath.Join(dir, lockName))
	if err != nil {
		return nil, fmt.Errorf("profile %s is in use by another camoufox mcp (%w)", dir, err)
	}
	p := &profile{browserDir: filepath.Join(dir, browserDir), unlock: unlock}
	if p.identity, err = loadIdentity(dir, path, osName); err != nil {
		unlock()
		return nil, err
	}
	return p, nil
}

func checkEmpty(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("profile: %w", err)
	}
	for _, e := range entries {
		if e.Name() != lockName && e.Name() != identityTemp {
			return fmt.Errorf("profile %s has files and no %s: its cookies would get a new identity; give an empty or new directory", dir, identityFile)
		}
	}
	return nil
}

func loadIdentity(dir, path, osName string) (identity, error) {
	var id identity
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		if err := newIdentity(dir, path, osName); err != nil {
			return id, err
		}
		data, err = os.ReadFile(path) // the first run reads what a later one will
	}
	if err != nil {
		return id, fmt.Errorf("profile identity: %w", err)
	}
	if err := json.Unmarshal(data, &id); err != nil {
		return id, fmt.Errorf("profile identity %s is unreadable: %w", path, err)
	}
	if id.Version != 1 {
		return id, fmt.Errorf("profile identity %s has version %d, and this camoufox reads 1", path, id.Version)
	}
	if id.Seed == [2]uint64{} {
		return id, fmt.Errorf("profile identity %s has no seed", path)
	}
	if err := id.Fingerprint.CheckFirefox(); err != nil {
		return id, fmt.Errorf("profile identity %s holds no Firefox fingerprint: %w", path, err)
	}
	if drawn, _ := id.Fingerprint["os"].(string); osName != "" && !strings.EqualFold(drawn, osName) {
		return id, fmt.Errorf("profile %s is a %s identity, not %s", dir, strings.ToLower(drawn), osName)
	}
	return id, nil
}

// newIdentity writes a whole identity file or none.
func newIdentity(dir, path, osName string) error {
	var oses []string
	if osName != "" {
		oses = []string{osName}
	}
	fp, err := fingerprint.Draw(oses...)
	if err != nil {
		return fmt.Errorf("profile identity: %w", err)
	}
	data, err := json.Marshal(identity{Version: 1, Seed: [2]uint64{rand.Uint64(), rand.Uint64()}, Fingerprint: fp})
	if err != nil {
		return fmt.Errorf("profile identity: %w", err)
	}
	temp := filepath.Join(dir, identityTemp)
	// A file left by a run that stopped here may not be 0600.
	if err := os.Remove(temp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("profile identity: %w", err)
	}
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return fmt.Errorf("profile identity: %w", err)
	}
	if err := os.Rename(temp, path); err != nil {
		return fmt.Errorf("profile identity: %w", err)
	}
	return nil
}
