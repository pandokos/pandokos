package password_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/password"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestCommonPasswords: a password of the list is refused in any letter case, whatever the length asked, after the
// rules of length and of the username; one that only contains it, and a random one, are accepted.
func TestCommonPasswords(t *testing.T) {
	const refused = "must not be a commonly used password"
	check := func(pw, username string, min int) string { return password.Check(secret.New(pw), username, min) }
	for _, pw := range []string{"iloveyou", "ILoveYou", "password1234", "PassWord1234", "PASSWORD1234", "123456789012", "aaaaaaaaaaaa", "анастасия", "АНАСТАСИЯ"} {
		if v := check(pw, "ada", 8); v != refused {
			t.Errorf("%q: %q, want %q", pw, v, refused)
		}
	}
	if v := check("password1234", "ada", 13); v != "must have at least 13 characters" {
		t.Errorf("a short one of the list: %q, want the rule of length", v)
	}
	if v := check("password1234", "Password1234", 12); v != "must not be the username" {
		t.Errorf("the username, which is in the list: %q, want the rule of the username", v)
	}
	for _, pw := range []string{"password1234!", " password1234", "correct horse battery staple"} {
		if v := check(pw, "ada", 8); v != "" {
			t.Errorf("%q: %q, want it accepted", pw, v)
		}
	}
	for range 1000 {
		if v := password.Check(random(t), "ada", 12); v != "" {
			t.Fatalf("a random password: %q", v)
		}
	}
}

// TestCommonPasswordData: the embedded file is what its record says: the header holds the count and the start of the
// digest of the body, the entries are sorted and different, and the record names a commit, the digest of the source and
// a licence whose text is beside it and in the notices.
func TestCommonPasswordData(t *testing.T) {
	read := func(path string) []byte {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	record := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(read("common.source"))), "\n") {
		k, v, ok := strings.Cut(line, ": ")
		if !ok || record[k] != "" {
			t.Fatalf("common.source: %q is not one `name: value`", line)
		}
		record[k] = v
	}

	data := read("common.bin")
	if len(data) < 16 || len(data) > 800<<10 {
		t.Fatalf("common.bin has %d bytes, want at most 800 KiB", len(data))
	}
	head, body := data[:16], data[16:]
	if string(head[:8]) != "PDKCMPW1" {
		t.Errorf("common.bin begins with %q", head[:8])
	}
	n := int(binary.BigEndian.Uint32(head[8:12]))
	if len(body) != 8*n || record["entries"] != strconv.Itoa(n) || n < 40000 {
		t.Errorf("the header counts %d entries, the body has %d bytes and the record says %s", n, len(body), record["entries"])
	}
	if sum := sha256.Sum256(body); !bytes.Equal(head[12:16], sum[:4]) {
		t.Errorf("the header has the digest %x, the body %x", head[12:16], sum[:4])
	}
	for i := 8; i+8 <= len(body); i += 8 {
		if bytes.Compare(body[i-8:i], body[i:i+8]) >= 0 {
			t.Fatalf("entry %d is not after the one before it", i/8)
		}
	}

	if !regexp.MustCompile(`^https://raw\.githubusercontent\.com/danielmiessler/SecLists/[0-9a-f]{40}/\S+$`).MatchString(record["source"]) || !strings.Contains(record["source"], "/"+record["commit"]+"/") {
		t.Errorf("the source %q does not name the commit %q", record["source"], record["commit"])
	}
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(record["sha256"]) {
		t.Errorf("sha256 is %q", record["sha256"])
	}
	licence := read("common.LICENSE")
	if sum := sha256.Sum256(licence); record["license"] != "MIT" || record["license_sha256"] != hex.EncodeToString(sum[:]) || !strings.HasPrefix(string(licence), "MIT License\n") {
		t.Errorf("the licence %q with the digest %q is not the text of common.LICENSE", record["license"], record["license_sha256"])
	}
	root := testutil.RepoRoot(t)
	notices := string(read(filepath.Join(root, "docs", "reference", "notices.md")))
	for _, want := range []string{"SecLists", record["commit"], "Copyright (c) 2018 Daniel Miessler"} {
		if !strings.Contains(notices, want) {
			t.Errorf("docs/reference/notices.md does not have %q", want)
		}
	}
	if !strings.Contains(string(licence), "Copyright (c) 2018 Daniel Miessler") {
		t.Error("common.LICENSE does not name the holder of the notices")
	}
}
