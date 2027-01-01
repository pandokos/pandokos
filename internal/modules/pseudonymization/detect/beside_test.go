package detect_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

// TestBeside is T-1923: a known value beside other characters is found. A letter or a digit that goes on its word
// or its number, with nothing between, makes it another value.
func TestBeside(t *testing.T) {
	v := holding(key("phone", "3331234567"), key("email", "mario@example.com"), key("email", "luca@example.com"),
		key("name", "mario"), key("name", "王伟"), other("TICKET", "X-77"))
	mail := func(s string) want { return want{part: s, kind: "email"} }
	phone := func(s string) want { return want{part: s, kind: "phone"} }
	for i, c := range []struct {
		text  string
		wants []want
	}{
		{"scrivi a Mario@Example.com oggi", []want{mail("Mario@Example.com")}},
		{"mario@example.com", []want{mail("mario@example.com")}},
		{"a @ b e @luca", nil},
		{"email:mario@example.com", []want{mail("mario@example.com")}},
		{"mario@example.com,luca@example.com", []want{mail("mario@example.com"), mail("luca@example.com")}},
		{"<a href='mailto:mario@example.com?cc=luca@example.com'>", []want{mail("mario@example.com"), mail("luca@example.com")}},
		{"to=mario@example.com/x", []want{mail("mario@example.com")}},
		{"mario@example.com.Grazie", []want{mail("mario@example.com")}},
		{"xmario@example.com e mario@example.community", []want{name("mario")}},
		{"al 3331234567 12 volte", []want{phone("3331234567")}},
		{"tel:3331234567;ext=2", []want{phone("3331234567")}},
		{"a,3331234567,b", []want{phone("3331234567")}},
		{"电话3331234567号", []want{phone("3331234567")}},
		{"q=%403331234567", []want{phone("3331234567")}},
		{"13331234567 e 33312345670 e AB3331234567", nil},
		{"utente mario85, id 7mario", []want{name("mario"), name("mario")}},
		{"我叫王伟。", []want{name("王伟")}},
		{"Mariolino", nil},
		{"code=X-77&n=1", []want{{part: "X-77", kind: "other", label: "TICKET"}}},
		{"X-771 AX-77", nil},
	} {
		one(t, fmt.Sprintf("case %d", i), v, c.text, nil, c.wants...)
	}
}

// TestBesideAnything is T-1923 as a property: a known value of any kind, between any two separators, is found
// whole.
func TestBesideAnything(t *testing.T) {
	values := []struct{ kind, label, key, written string }{
		{"name", "", "mario", "Mario"},
		{"name", "", "nicol\u00f2", "Nicol\u00f2"},
		{"name", "", "de luca", "De Luca"},
		{"phone", "", "3331234567", "333 123 4567"},
		{"phone", "", "061234567", "06/1234567"},
		{"email", "", "anna.o'neil@example.com", "Anna.O'Neil@example.com"},
		{"tax_code", "", "VRDGLI85M41F205X", "vrdgli85m41f205x"},
		{"iban", "", "IT60X0542811101000000123456", "IT60 X054 2811 1010 0000 0123 456"},
		{"bank_account", "", "IT60X0542811101000000123456", "IT60 X054 2811 1010 0000 0123 456"},
		{"place", "", "borgo zzyzx", "Borgo  Zzyzx"},
		{"organization", "", "alfa zzyzx spa", "Alfa Zzyzx SpA"},
		{"identity_document", "", "ca 12345 zz", "CA 12345 ZZ"},
		{"id_code", "", "zz-99/b", "ZZ-99/B"},
		{"date", "", "3 maggio 1980", "3 Maggio 1980"},
		{"account", "", "zzyzx_77", "Zzyzx_77"},
		{"secret", "", "s3-gr3t0!x", "S3-gr3t0!X"},
		{"network_address", "", "10.20.30.40", "10.20.30.40"},
		{"url", "", "https://example.com/a?b=1", "https://Example.com/a?b=1"},
		{"coordinates", "", "45.4642, 9.1900", "45.4642,  9.1900"},
		{"vehicle", "", "zz123yy", "ZZ123YY"},
		{"card", "", "4111111111111111", "4111 1111 1111 1111"},
		{"vat", "", "IT01234567890", "IT01234567890"},
		{"address", "", "via roma 12", "Via Roma, 12"},
		{"other", "TICKET", "AB/77-x", "AB/77-x"},
	}
	separators := []string{
		" ", ", ", ",", ";", ":", "=", "/", "\"", "'", "(", ")", "[", "]", "{", "}", "<", ">", "|", "&", "?", "#", "*", ".",
		"-", "_", "\t", "\n", " - ", "\",\"", "mailto:", "tel:", "email=", "&q=", "%2C", "%3D", " 12 ", " 2026, ", "，", "、", "。",
	}
	// Letters of other alphabets, glued with nothing between: a Latin value or a number ends there.
	glued := []string{"漢", "ト", "ы", "α"}
	none := ruled(t, nil)
	for _, exact := range []bool{false, true} {
		for i, x := range values {
			v := holding(value{kind: x.kind, label: x.label, key: x.key})
			written := x.written
			if exact {
				v = newVault()
				v.state.Options.Restore = canon.Exact // before the value is held, which is compared as the scope says
				v.hold(value{kind: x.kind, label: x.label, key: written})
			}
			random := rand.New(rand.NewPCG(1, uint64(i)))
			pick := func() string {
				if x.kind != "name" || !strings.HasSuffix(written, "\u00f2") {
					if n := random.IntN(len(separators) + len(glued)); n >= len(separators) {
						return glued[n-len(separators)]
					}
				}
				return separators[random.IntN(len(separators))]
			}
			for n := range 400 {
				before, after := "xx"+pick(), pick()+"yy"
				if c := after[0]; c >= 'a' && c <= 'z' {
					after = "," + after // a label glued after the value would go on its word
				}
				if n%10 == 0 {
					before, after = "", ""
				}
				vs := views(t, before+written+after)
				if len(vs[0].Leaves()) > 0 {
					continue
				}
				from, to := len(before), len(before)+len(written)
				covered := false
				got, _, _ := call(t, marking(), none, v, before+written+after)
				for _, f := range got[0] {
					covered = covered || f.Start <= from && f.End >= to
				}
				if !covered {
					t.Fatalf("exact %v, value %d (%s), history %d: not found between %q and %q", exact, i, x.kind, n, before, after)
				}
			}
		}
	}
}

// TestRequestID: the line of a failed request has the identifier the caller gave.
func TestRequestID(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	var log strings.Builder
	p := &detect.Pipeline{Recognizer: client(t, f.URL, func(o *recognizer.Options) {
		o.Logger = slog.New(slog.NewTextHandler(io.Writer(&log), nil))
	})}
	_, err := p.Recognize(context.Background(), "all", views(t, "ciao"), detect.Request{Kinds: named},
		recognizer.WithRequestID("req-1234"))
	if err == nil || !strings.Contains(log.String(), "request_id=req-1234") {
		t.Errorf("no line with the identifier: %v", err)
	}
}
