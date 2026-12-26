// Command commongen writes the list of commonly used passwords that the package password embeds, common.bin, from a
// local copy of the published list. It fetches nothing, and the same file gives the same bytes.
//
//	go run ./internal/kernel/password/commongen -src <file>
//
// common.source names the published list. A file whose SHA-256 is not the one written there is refused, and so is a
// result whose number of entries is not.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	mark          = "PDKCMPW1"
	minCharacters = 8 // the shortest password a configuration accepts
	entrySize     = 8
)

func main() {
	src := flag.String("src", "", "the local copy of the published list")
	dir := flag.String("dir", "internal/kernel/password", "the directory of common.source and common.bin")
	flag.Parse()
	if err := run(*src, *dir, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "commongen:", err)
		os.Exit(1)
	}
}

func run(src, dir string, out io.Writer) error {
	record, err := os.ReadFile(filepath.Join(dir, "common.source")) //nolint:gosec // the directory of the command line
	if err != nil {
		return err
	}
	list, err := os.ReadFile(src) //nolint:gosec // the file of the command line
	if err != nil {
		return err
	}
	if sum := sha256.Sum256(list); hex.EncodeToString(sum[:]) != field(record, "sha256") {
		return fmt.Errorf("%s has the SHA-256 %x, common.source says %s", src, sum, field(record, "sha256"))
	}
	data, n := encode(list)
	if strconv.Itoa(n) != field(record, "entries") {
		return fmt.Errorf("the list gives %d entries, common.source says %s", n, field(record, "entries"))
	}
	if err := os.WriteFile(filepath.Join(dir, "common.bin"), data, 0o644); err != nil { //nolint:gosec // a file of the repository
		return err
	}
	_, err = fmt.Fprintf(out, "%d entries, %d bytes\n", n, len(data))
	return err
}

// field returns the value of a line "name: value" of the record, or "".
func field(record []byte, name string) string {
	for _, line := range strings.Split(string(record), "\n") {
		if v, ok := strings.CutPrefix(line, name+": "); ok {
			return v
		}
	}
	return ""
}

// encode returns the embedded form of a list with one password in each line, and the number of its entries.
func encode(list []byte) ([]byte, int) {
	var entries [][entrySize]byte
	for _, pw := range strings.Split(string(list), "\n") {
		pw = strings.ToLower(strings.TrimSuffix(pw, "\r"))
		if utf8.RuneCountInString(pw) < minCharacters {
			continue
		}
		sum := sha256.Sum256([]byte(pw))
		entries = append(entries, [entrySize]byte(sum[:entrySize]))
	}
	slices.SortFunc(entries, func(a, b [entrySize]byte) int { return bytes.Compare(a[:], b[:]) })
	entries = slices.Compact(entries)
	body := make([]byte, 0, len(entries)*entrySize)
	for _, e := range entries {
		body = append(body, e[:]...)
	}
	sum := sha256.Sum256(body)
	data := binary.BigEndian.AppendUint32([]byte(mark), uint32(len(entries))) //nolint:gosec // a list of a hundred thousand lines
	data = append(data, sum[:4]...)
	return append(data, body...), len(entries)
}
