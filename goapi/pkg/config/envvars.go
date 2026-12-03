package config

import (
	"encoding/json"
	"fmt"
	"math"
	"runtime"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Chunk size limits of CAMOU_CONFIG_N and CAMOU_PREFS_N mirror
// python/src/camoufox/utils.py:get_env_vars and get_pref_env_vars:
//
//	chunk_size = 2047 if OS_NAME == 'win' else 32767
//
// The Windows limit is the historical environment-block per-variable
// cap; Unix-like systems use a larger 32 KiB chunk.
const (
	chunkSizeWindows = 2047
	chunkSizeUnix    = 32767
)

// HostOS reports the runtime OS in the same vocabulary the rest of
// this package uses: "windows", "macos", "linux", or "other".
func HostOS() string {
	switch runtime.GOOS {
	case "windows":
		return "windows"
	case "darwin":
		return "macos"
	case "linux":
		return "linux"
	default:
		return runtime.GOOS
	}
}

// ChunkSizeFor returns the byte-budget for a single CAMOU_CONFIG_N or CAMOU_PREFS_N
// variable on the given target host OS ("windows" gets the smaller
// limit; everything else gets the Unix limit).
func ChunkSizeFor(hostOS string) int {
	if hostOS == "windows" {
		return chunkSizeWindows
	}
	return chunkSizeUnix
}

// Marshal serializes the Config (merging Extra) into a single JSON
// blob — the exact same shape orjson.dumps produces in the Python
// reference (utils.py:get_env_vars).
func (c *Config) Marshal() ([]byte, error) {
	if c == nil {
		return []byte("{}"), nil
	}
	// Round-trip through a generic map so caller-supplied Extra keys
	// are merged with the named fields. Named-field keys win on
	// collision because Extra is applied after.
	named, err := json.Marshal(structCopy(c))
	if err != nil {
		return nil, fmt.Errorf("config: marshal named: %w", err)
	}
	if len(c.Extra) == 0 {
		return named, nil
	}
	var merged map[string]json.RawMessage
	if err := json.Unmarshal(named, &merged); err != nil {
		return nil, fmt.Errorf("config: re-decode: %w", err)
	}
	for k, v := range c.Extra {
		if _, exists := merged[k]; exists {
			continue
		}
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("config: marshal extra %q: %w", k, err)
		}
		merged[k] = raw
	}
	return json.Marshal(merged)
}

// EnvVars returns the CAMOU_CONFIG_N entries to inject into the
// browser's environment. hostOS controls the chunk-size cap and
// should match the OS the binary is launched on (NOT the spoofed
// navigator OS); pass an empty string to detect from runtime.GOOS.
//
// Each returned string is in "KEY=VALUE" form, ready to append to
// (*exec.Cmd).Env.
func (c *Config) EnvVars(hostOS string) ([]string, error) {
	blob, err := c.Marshal()
	if err != nil {
		return nil, err
	}
	out := chunkEnv("CAMOU_CONFIG", string(blob), hostOS)
	if len(out) == 0 {
		// Always emit at least one chunk so the parser sees an empty
		// object instead of an unset variable.
		out = append(out, "CAMOU_CONFIG_1="+string(blob))
	}
	return out, nil
}

// PrefsEnvVars returns the CAMOU_PREFS_N entries through which
// browser/settings/camoufox.cfg applies the launch prefs at startup, as
// utils.get_pref_env_vars writes them. Browser.enable sets them only after
// startup, too late for a pref Gecko reads while starting up (#559).
func PrefsEnvVars(prefs map[string]any, hostOS string) ([]string, error) {
	if len(prefs) == 0 {
		return nil, nil
	}
	blob, err := json.Marshal(prefs)
	if err != nil {
		return nil, fmt.Errorf("config: marshal prefs: %w", err)
	}
	// The loader quits the browser on a value it cannot apply, and the browser's
	// stderr is discarded by default: refuse such a value here, by name.
	var values map[string]json.RawMessage
	if err := json.Unmarshal(blob, &values); err != nil {
		return nil, fmt.Errorf("config: re-decode prefs: %w", err)
	}
	for name, raw := range values {
		var v any
		_ = json.Unmarshal(raw, &v)
		switch v := v.(type) {
		case string, bool:
			continue
		case float64:
			if v == math.Trunc(v) {
				continue
			}
		}
		return nil, fmt.Errorf("config: pref %q is %s: camoufox.cfg applies only a string, an integer or a boolean", name, raw)
	}
	// ASCII only, as Python's ensure_ascii: on Windows autoconfig's getenv() reads
	// the environment through the ANSI code page, which would mangle raw UTF-8.
	// Outside a string JSON is ASCII, so every rune escaped here is in one.
	var ascii strings.Builder
	for _, r := range string(blob) {
		if r < utf8.RuneSelf {
			ascii.WriteRune(r)
			continue
		}
		for _, u := range utf16.Encode([]rune{r}) {
			fmt.Fprintf(&ascii, `\u%04x`, u)
		}
	}
	return chunkEnv("CAMOU_PREFS", ascii.String(), hostOS), nil
}

// chunkEnv splits value into NAME_1..N entries of at most ChunkSizeFor(hostOS)
// bytes; an empty hostOS means this host.
func chunkEnv(name, value, hostOS string) []string {
	if hostOS == "" {
		hostOS = HostOS()
	}
	size := ChunkSizeFor(hostOS)
	var out []string
	for i := 0; i < len(value); i += size {
		out = append(out, fmt.Sprintf("%s_%d=%s", name, i/size+1, value[i:min(i+size, len(value))]))
	}
	return out
}

// structCopy returns a shallow copy of c with Extra cleared so json
// encoding only walks the tagged fields.
func structCopy(c *Config) *Config {
	cp := *c
	cp.Extra = nil
	return &cp
}
