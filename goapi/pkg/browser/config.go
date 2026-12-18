package browser

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

const configFile = "config.json"

// userConfig is config.json, multiversion.load_config: the user's choice of build.
// It is an open map, because the file is shared with the Python and TypeScript
// launchers and a key this library does not read is theirs to keep. The keys
// it reads are `channel`, `pinned`, `pinned_sha` and `active_version`.
type userConfig map[string]any

// loadConfig reads config.json from the cache. A missing file, or one that is
// not a JSON object, is an empty config, as in Python.
func loadConfig(cache string) userConfig {
	return userConfig(loadJSONObject(filepath.Join(cache, configFile)))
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

// saveConfig is multiversion.save_config.
func saveConfig(cache string, c userConfig) error {
	return saveJSONObject(cache, configFile, c)
}

// loadJSONObject reads a JSON object, keeping numbers as written. Anything else
// is an empty object.
func loadJSONObject(path string) map[string]any {
	data, err := os.ReadFile(path)
	if err != nil {
		return map[string]any{}
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var m map[string]any
	if dec.Decode(&m) != nil || m == nil {
		return map[string]any{}
	}
	return m
}

// saveJSONObject writes m as orjson's OPT_INDENT_2 does, through a rename so a
// reader sees the whole file or the one before. It touches the compatibility
// flag: without it Python deletes a cache directory that holds data, and this
// file is data.
func saveJSONObject(cache, name string, m any) error {
	if err := os.MkdirAll(cache, 0o755); err != nil {
		return fmt.Errorf("browser: %w", err)
	}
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
	if err := os.Rename(tmp.Name(), filepath.Join(cache, name)); err != nil {
		return fmt.Errorf("browser: write %s: %w", name, err)
	}
	return touchFlag(cache)
}

func touchFlag(cache string) error {
	f, err := os.OpenFile(filepath.Join(cache, compatFlag), os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("browser: %w", err)
	}
	return f.Close()
}
