package gateway

import (
	"bytes"
	"io"
	"strings"
)

// holds reports whether the name or a value of a header has the credential in it. The name is compared without case,
// because the library rewrites the case of the names it reads.
func holds(name string, values []string, credential string) bool {
	if credential == "" {
		return false
	}
	if len(name) >= len(credential) && strings.Contains(strings.ToLower(name), strings.ToLower(credential)) {
		return true
	}
	for _, v := range values {
		if strings.Contains(v, credential) {
			return true
		}
	}
	return false
}

// maskedBody is a body in which every occurrence of the credential is as many asterisks: no length changes. Bytes are
// read into the caller's buffer and searched there; only an end of them that may begin the credential waits for the
// next read, and such an end is a beginning of the credential, so its length is all there is to keep.
type maskedBody struct {
	src        io.ReadCloser
	credential []byte
	begun      int    // how many bytes of the credential the last read ended with; the caller has not been given them
	small      []byte // read into when the caller's buffer is too short
	ready      []byte // the part of small the caller is still to be given
	err        error  // given after ready
}

func maskBody(src io.ReadCloser, credential string) io.ReadCloser {
	if credential == "" {
		return src
	}
	return &maskedBody{src: src, credential: []byte(credential)}
}

func (b *maskedBody) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for {
		if len(b.ready) > 0 {
			n := copy(p, b.ready)
			b.ready = b.ready[n:]
			return n, nil
		}
		if b.err != nil {
			return 0, b.err
		}
		if len(p) < 2*len(b.credential) {
			if b.small == nil {
				b.small = make([]byte, 2*len(b.credential))
			}
			b.ready, b.err = b.next(b.small)
			continue
		}
		var out []byte
		if out, b.err = b.next(p); len(out) > 0 || b.err != nil {
			return len(out), b.err
		}
	}
}

// next reads once into buf, which is longer than the credential, and returns what of it can be given.
func (b *maskedBody) next(buf []byte) ([]byte, error) {
	copy(buf, b.credential[:b.begun])
	n, err := b.src.Read(buf[b.begun:])
	out := buf[:b.begun+n]
	rest := out // what follows the last occurrence
	for {
		i := bytes.Index(rest, b.credential)
		if i < 0 {
			break
		}
		found := rest[i : i+len(b.credential)]
		for j := range found {
			found[j] = '*'
		}
		rest = rest[i+len(found):]
	}
	b.begun = 0
	if err == nil {
		b.begun = b.beginning(rest)
	}
	return out[:len(out)-b.begun], err
}

// beginning is the length of the longest end of p that begins the credential and is not all of it.
func (b *maskedBody) beginning(p []byte) int {
	end := p[max(0, len(p)-len(b.credential)+1):]
	for {
		i := bytes.IndexByte(end, b.credential[0])
		if i < 0 {
			return 0
		}
		if end = end[i:]; bytes.HasPrefix(b.credential, end) {
			return len(end)
		}
		end = end[1:]
	}
}

func (b *maskedBody) Close() error { return b.src.Close() }
