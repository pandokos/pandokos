package config

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"
)

// Fingerprint returns, for every key of scope installation, the first 16 hexadecimal characters of the
// SHA-256 of the key name and its effective value: what the instances publish so that they can tell
// that they disagree (sprint 8.1, section 5.14). Values of secrets are never read: a secret is never
// an installation key, and the walk skips every field that is not part of the configuration file.
func Fingerprint(c *Config) map[string]string {
	values := map[string]string{}
	flatten(reflect.ValueOf(c), "", values)
	out := map[string]string{}
	for _, k := range keyTable {
		if scopeOf(k.Name) != ScopeInstallation {
			continue
		}
		sum := sha256.Sum256([]byte(k.Name + "\x00" + values[k.Name]))
		out[k.Name] = hex.EncodeToString(sum[:8])
	}
	return out
}

// FingerprintDigest returns one digest of a whole fingerprint, equal for equal maps whatever the order
// they were built in.
func FingerprintDigest(m map[string]string) string {
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	sort.Strings(names)
	h := sha256.New()
	for _, n := range names {
		fmt.Fprintf(h, "%d:%s=%d:%s\n", len(n), n, len(m[n]), m[n])
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

// flatten records the effective value of every field of the configuration under its key name (the
// yaml path), as the file spells it: durations as text, lists joined by commas.
func flatten(v reflect.Value, prefix string, out map[string]string) {
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return
	}
	t := v.Type()
	for i := range t.NumField() {
		f := t.Field(i)
		tag, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		if !f.IsExported() || tag == "-" || tag == "" {
			continue
		}
		name := prefix + tag
		fv := v.Field(i)
		switch {
		case fv.Type() == reflect.TypeOf(Duration(0)):
			out[name] = time.Duration(fv.Int()).String()
		case fv.Kind() == reflect.Struct || fv.Kind() == reflect.Pointer:
			flatten(fv, name+".", out)
		case fv.Kind() == reflect.Slice:
			parts := make([]string, fv.Len())
			for j := range parts {
				parts[j] = fmt.Sprint(fv.Index(j).Interface())
			}
			out[name] = strings.Join(parts, ",")
		case fv.Kind() == reflect.Map:
			out[name] = fmt.Sprint(fv.Interface())
		default:
			out[name] = fmt.Sprint(fv.Interface())
		}
	}
}
