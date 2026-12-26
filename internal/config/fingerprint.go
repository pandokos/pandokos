package config

import (
	"fmt"
	"hash/fnv"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/secret"
)

// Fingerprint returns, for every key of scope installation, 16 hexadecimal characters of the 64-bit
// FNV-1a hash of the key name and its effective value: what the instances publish so that they can tell
// that they disagree (sprint 8.1, section 5.14). It is an equality check between instances and not a
// protection of anything: installation values are not secret (they are published in the store), so
// the hash is deliberately not cryptographic and no cryptographic hash is applied to configuration
// values. Values that are not installation keys are never read: a secret, or the path of a password
// file, is never an installation key, and the walk decides on the name before it reads a value.
func Fingerprint(c *Config) map[string]string {
	values := flatten(reflect.ValueOf(c), "", map[string]string{})
	out := map[string]string{}
	for _, k := range keyTable {
		if scopeOf(k.Name) != ScopeInstallation {
			continue
		}
		h := fnv.New64a()
		_, _ = h.Write([]byte(k.Name + "\x00" + values[k.Name]))
		out[k.Name] = fmt.Sprintf("%016x", h.Sum64())
	}
	return out
}

// FingerprintDigest returns one digest of a whole fingerprint, equal for equal maps whatever the order
// they were built in: 16 hexadecimal characters of a 64-bit FNV-1a hash (not cryptographic, as
// Fingerprint) over the length-prefixed names and values.
func FingerprintDigest(m map[string]string) string {
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	sort.Strings(names)
	h := fnv.New64a()
	for _, n := range names {
		fmt.Fprintf(h, "%d:%s=%d:%s\n", len(n), n, len(m[n]), m[n])
	}
	return fmt.Sprintf("%016x", h.Sum64())
}

var (
	secretType   = reflect.TypeOf(secret.Secret{})
	durationType = reflect.TypeOf(Duration(0))
)

// flatten records into out the effective value of every field of the configuration whose key is of scope
// installation, under its key name (the yaml path), as the file spells it: durations as text, lists
// joined by commas. The name is decided before the value is read: a key of another scope, a key that
// ends in password_file and a field that holds a secret are never read. It returns out.
func flatten(v reflect.Value, prefix string, out map[string]string) map[string]string {
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return out
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return out
	}
	t := v.Type()
	for i := range t.NumField() {
		f := t.Field(i)
		tag, opts, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		if f.Anonymous && opts == "inline" {
			flatten(v.Field(i), prefix, out)
			continue
		}
		if !f.IsExported() || tag == "-" || tag == "" || strings.HasSuffix(tag, "password_file") {
			continue
		}
		ft := f.Type
		if ft == secretType || ((ft.Kind() == reflect.Slice || ft.Kind() == reflect.Map) && ft.Elem() == secretType) {
			continue
		}
		name := prefix + tag
		fv := v.Field(i)
		switch {
		case (fv.Kind() == reflect.Struct && ft != durationType) || fv.Kind() == reflect.Pointer:
			flatten(fv, name+".", out)
		case scopeOf(name) != ScopeInstallation:
			// not an installation key: the value is not read
		case ft == durationType:
			out[name] = time.Duration(fv.Int()).String()
		case fv.Kind() == reflect.Slice:
			parts := make([]string, fv.Len())
			for j := range parts {
				parts[j] = fmt.Sprint(fv.Index(j).Interface())
			}
			out[name] = strings.Join(parts, ",")
		default:
			out[name] = fmt.Sprint(fv.Interface())
		}
	}
	return out
}
