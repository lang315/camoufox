package fingerprint

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/lang315/camoufox/goapi/pkg/config"
)

// IdentitySalt is identity_salt (python/src/camoufox/fingerprints.py) for an
// identity the caller pinned: the first 8 bytes, big-endian, of the SHA-256 of
// the value as orjson writes it with sorted keys. The same pinned preset or
// config, or a fingerprint goapi saved itself, gets the same salt, and so the
// same fonts and voices, in both launchers. A fingerprint Python saved with an
// integral float such as 1920.0 does not: JSON decoding here makes it a float64,
// which is written as an integer (#738).
//
// A float64 with no fraction is written as an integer: JSON decoding makes every
// number a float64, so a Python int (the common case) cannot otherwise be told
// apart from a Python float such as 2.0. A json.Number keeps its own spelling.
func IdentitySalt(pinned any) (uint64, error) {
	raw, err := json.Marshal(pinned)
	if err != nil {
		return 0, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return 0, err
	}
	var b strings.Builder
	if err := writeOrjson(&b, v); err != nil {
		return 0, err
	}
	sum := sha256.Sum256([]byte(b.String()))
	return binary.BigEndian.Uint64(sum[:8]), nil
}

// writeOrjson writes v as orjson.dumps(v, option=OPT_SORT_KEYS) does.
func writeOrjson(b *strings.Builder, v any) error {
	switch v := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(v))
	case string:
		writeOrjsonString(b, v)
	case json.Number:
		s := v.String()
		if !strings.ContainsAny(s, ".eE") {
			b.WriteString(s)
			return nil
		}
		f, err := v.Float64()
		if err != nil {
			return err
		}
		if f == math.Trunc(f) && math.Abs(f) < 1e16 {
			// A float spelled with a fraction, as Python's 2.0.
			b.WriteString(strconv.FormatFloat(f, 'f', -1, 64) + ".0")
			return nil
		}
		b.WriteString(orjsonFloat(f))
	case []any:
		b.WriteByte('[')
		for i, e := range v {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := writeOrjson(b, e); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			writeOrjsonString(b, k)
			b.WriteByte(':')
			if err := writeOrjson(b, v[k]); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	default:
		return fmt.Errorf("fingerprint: cannot salt a %s", reflect.TypeOf(v))
	}
	return nil
}

// orjsonFloat writes a float with a fraction as orjson does: the shortest
// digits, in exponent form ("1e+22", "1e-7") only outside [1e-6, 1e21).
func orjsonFloat(f float64) string {
	if a := math.Abs(f); a != 0 && (a < 1e-6 || a >= 1e21) {
		s := strconv.FormatFloat(f, 'e', -1, 64)
		mant, exp, _ := strings.Cut(s, "e")
		sign, digits := exp[:1], strings.TrimLeft(exp[1:], "0")
		return mant + "e" + sign + digits
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// writeOrjsonString writes s as UTF-8, escaping only what JSON requires.
func writeOrjsonString(b *strings.Builder, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		default:
			if r < 0x20 {
				fmt.Fprintf(b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
}

// uaVersion is the browser's version in a UA: "rv:158.0" and "Firefox/158.0".
var uaVersion = regexp.MustCompile(`(rv:|Firefox/)[0-9][0-9.]*`)

// IdentitySeed is identity_seed: the seed of an identity's fonts, voices and
// media devices, a CRC-32 of the presented identity and its salt. The UA's
// browser version is left out, so an identity keeps its draws across browser
// upgrades.
func IdentitySeed(cfg *config.Config, salt uint64) uint32 {
	str := func(p *uint32) string {
		if p == nil {
			return ""
		}
		return strconv.FormatUint(uint64(*p), 10)
	}
	parts := []string{
		uaVersion.ReplaceAllString(cfg.NavigatorUserAgent, "$1"),
		cfg.NavigatorPlatform,
		str(cfg.ScreenWidth),
		str(cfg.ScreenHeight),
		str(cfg.NavigatorHardwareConcurrency),
		strconv.FormatUint(salt, 10),
	}
	return crc32.ChecksumIEEE([]byte(strings.Join(parts, "|")))
}
