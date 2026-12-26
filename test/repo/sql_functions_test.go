package repo

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// sqlFunction is one definition of a function in a migration: its name without the schema, its body, and where
// the whole statement is in the text.
type sqlFunction struct {
	name, body string
	start, end int
}

// sqlFunctions returns the definitions of functions in the SQL text, in order. It walks the text, so that a
// comment or a quoted text is never read as SQL. A body has one of three forms: between a dollar tag and the same
// tag after AS, from RETURN to the semicolon, or from BEGIN ATOMIC to its END. A definition with none of the
// three is an error.
func sqlFunctions(sql string) ([]sqlFunction, error) {
	var out []sqlFunction
	s := &sqlScanner{sql: sql}
	for tok := s.next(); tok.text != ""; tok = s.next() {
		if !tok.is("CREATE") {
			continue
		}
		start := tok.start
		if tok = s.next(); tok.is("OR") {
			s.next() // REPLACE
			tok = s.next()
		}
		if !tok.is("FUNCTION") {
			continue
		}
		name := s.next().text
		if dot := s.next(); dot.text == "." {
			name = s.next().text
		}
		body, ok := s.body()
		if !ok {
			return nil, fmt.Errorf("the function %s has no body of a form this reader knows", name)
		}
		out = append(out, sqlFunction{name: strings.ToLower(name), body: body, start: start, end: s.pos})
	}
	return out, nil
}

// sqlToken is a word, a quoted text, a dollar tag or one other character.
type sqlToken struct {
	text  string
	start int
}

func (t sqlToken) is(word string) bool { return strings.EqualFold(t.text, word) }

type sqlScanner struct {
	sql string
	pos int
}

var (
	reSQLWord   = regexp.MustCompile(`^[\pL_][\pL\pN_$]*`)
	reDollarTag = regexp.MustCompile(`^\$([\pL_][\pL\pN_]*)?\$`)
)

// next returns the next token after the comments and the space; its text is empty at the end.
func (s *sqlScanner) next() sqlToken {
	for s.pos < len(s.sql) {
		rest := s.sql[s.pos:]
		switch {
		case strings.ContainsRune(" \t\r\n", rune(rest[0])):
			s.pos++
		case strings.HasPrefix(rest, "--"):
			if i := strings.IndexByte(rest, '\n'); i >= 0 {
				s.pos += i
			} else {
				s.pos = len(s.sql)
			}
		case strings.HasPrefix(rest, "/*"):
			s.blockComment()
		default:
			t := sqlToken{start: s.pos}
			switch {
			case rest[0] == '\'' || rest[0] == '"':
				s.quoted(rest[0], false)
			case (rest[0] == 'E' || rest[0] == 'e') && len(rest) > 1 && rest[1] == '\'':
				s.pos++
				s.quoted('\'', true)
			case reDollarTag.MatchString(rest):
				s.pos += len(reDollarTag.FindString(rest))
			case reSQLWord.MatchString(rest):
				s.pos += len(reSQLWord.FindString(rest))
			default:
				s.pos++
			}
			t.text = s.sql[t.start:s.pos]
			return t
		}
	}
	return sqlToken{start: s.pos}
}

// blockComment skips a comment; PostgreSQL lets them nest.
func (s *sqlScanner) blockComment() {
	for depth := 0; s.pos < len(s.sql); {
		switch {
		case strings.HasPrefix(s.sql[s.pos:], "/*"):
			depth, s.pos = depth+1, s.pos+2
		case strings.HasPrefix(s.sql[s.pos:], "*/"):
			depth, s.pos = depth-1, s.pos+2
			if depth == 0 {
				return
			}
		default:
			s.pos++
		}
	}
}

// quoted skips a quoted text or name. A doubled quote does not end it, nor, with escapes, a quote after a
// backslash.
func (s *sqlScanner) quoted(quote byte, escapes bool) {
	for s.pos++; s.pos < len(s.sql); s.pos++ {
		switch {
		case escapes && s.sql[s.pos] == '\\':
			s.pos++
		case s.sql[s.pos] != quote:
		case s.pos+1 < len(s.sql) && s.sql[s.pos+1] == quote:
			s.pos++
		default:
			s.pos++
			return
		}
	}
}

// body reads the rest of the definition, through its semicolon, and returns the body.
func (s *sqlScanner) body() (body string, ok bool) {
	depth, previous := 0, sqlToken{}
	for tok := s.next(); tok.text != ""; previous, tok = tok, s.next() {
		switch {
		case tok.text == "(":
			depth++
		case tok.text == ")":
			depth--
		case depth > 0:
		case tok.text == ";":
			return body, ok
		case ok:
		case previous.is("AS") && reDollarTag.MatchString(tok.text):
			end := strings.Index(s.sql[s.pos:], tok.text)
			if end < 0 {
				return "", false
			}
			body, ok = s.sql[s.pos:s.pos+end], true
			s.pos += end + len(tok.text)
		case tok.is("RETURN"):
			for t := s.next(); t.text != ""; t = s.next() {
				if t.text == ";" {
					return s.sql[tok.start:t.start], true
				}
			}
		case tok.is("ATOMIC") && previous.is("BEGIN"):
			// The END of a CASE is not the END of the body.
			cases := 0
			for t := s.next(); t.text != ""; t = s.next() {
				switch {
				case t.is("CASE"):
					cases++
				case t.is("END") && cases > 0:
					cases--
				case t.is("END"):
					body, ok = s.sql[previous.start:s.pos], true
				}
				if ok {
					break
				}
			}
		}
	}
	return body, ok
}

// functionsOf are the functions of a migration file; a definition that cannot be read fails the test.
func functionsOf(t *testing.T, f contractMigration) []sqlFunction {
	t.Helper()
	out, err := sqlFunctions(f.sql)
	if err != nil {
		t.Fatalf("%s/%s: %v", f.dir, f.name, err)
	}
	return out
}

// TestReaderOfSQLFunctions is T-R245: the forms of a body on a table of texts, and on the migrations as many
// functions as there are headers.
func TestReaderOfSQLFunctions(t *testing.T) {
	const tagged = "CREATE FUNCTION pandokos.a() RETURNS int LANGUAGE sql AS $$ SELECT 1 $$;\n"
	for name, c := range map[string]struct {
		sql  string
		want map[string]string
	}{
		"dollar tag": {"CREATE OR REPLACE FUNCTION pandokos.a(x int) RETURNS int AS $body$ SELECT $$;$$ $body$ LANGUAGE sql;",
			map[string]string{"a": " SELECT $$;$$ "}},
		"expression": {"CREATE FUNCTION pandokos.a() RETURNS int LANGUAGE sql\nRETURN (SELECT 1);\n",
			map[string]string{"a": "RETURN (SELECT 1)"}},
		"block": {"CREATE FUNCTION pandokos.a() RETURNS void LANGUAGE sql\nBEGIN ATOMIC\n SELECT CASE WHEN true THEN 1 END;\n SELECT 2;\nEND;\n" + strings.ReplaceAll(tagged, ".a(", ".b("),
			map[string]string{"a": "BEGIN ATOMIC\n SELECT CASE WHEN true THEN 1 END;\n SELECT 2;\nEND", "b": " SELECT 1 "}},
		"comments that hold a tag": {"-- CREATE FUNCTION pandokos.gone() AS $$\n/* $$ /* ; */ RETURN */\nCREATE FUNCTION pandokos.a() -- $$ ;\n RETURNS int /* $$ */ RETURN 1;",
			map[string]string{"a": "RETURN 1"}},
		"quoted text": {"COMMENT ON TABLE x IS 'CREATE FUNCTION pandokos.gone() $$';\nCREATE FUNCTION pandokos.a(x text DEFAULT '$$;RETURN') RETURNS text RETURN E'\\';' || 'a'';b';",
			map[string]string{"a": "RETURN E'\\';' || 'a'';b'"}},
		"the first has no tag": {"CREATE FUNCTION pandokos.a() RETURNS int RETURN 1;\n" + strings.ReplaceAll(tagged, ".a(", ".b("),
			map[string]string{"a": "RETURN 1", "b": " SELECT 1 "}},
		"default with parentheses": {"CREATE FUNCTION pandokos.a(x timestamptz DEFAULT now(), y text DEFAULT lower(('A'))) RETURNS int AS $$ SELECT 2 $$ LANGUAGE sql;",
			map[string]string{"a": " SELECT 2 "}},
	} {
		got, err := sqlFunctions(c.sql)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		bodies := map[string]string{}
		for _, f := range got {
			bodies[f.name] = f.body
			if text := c.sql[f.start:f.end]; !strings.HasPrefix(text, "CREATE") || !strings.HasSuffix(text, ";") {
				t.Errorf("%s: the statement of %s is %q", name, f.name, text)
			}
		}
		if !maps.Equal(bodies, c.want) {
			t.Errorf("%s: %q, want %q", name, slices.Collect(maps.Values(bodies)), c.want)
		}
	}
	for _, sql := range []string{
		"CREATE FUNCTION pandokos.a() RETURNS int AS 'SELECT 1' LANGUAGE sql;\n" + tagged,
		"CREATE FUNCTION pandokos.a() RETURNS int LANGUAGE sql;\n" + tagged,
		"CREATE FUNCTION pandokos.a() RETURNS int AS $$ SELECT 1",
		"CREATE FUNCTION pandokos.a() RETURNS void BEGIN ATOMIC SELECT 1;",
	} {
		if got, err := sqlFunctions(sql); err == nil {
			t.Errorf("(-) %q was read as %d functions", sql, len(got))
		}
	}

	header := regexp.MustCompile(`(?im)^[ \t]*CREATE\s+(?:OR\s+REPLACE\s+)?FUNCTION\b`)
	total := 0
	for _, f := range contractReadMigrations(t, contractMap(t)) {
		n := len(functionsOf(t, f))
		if want := len(header.FindAllString(f.sql, -1)); n != want {
			t.Errorf("%s/%s: %d functions, %d headers", f.dir, f.name, n, want)
		}
		total += n
	}
	if total == 0 {
		t.Error("the migrations define no function")
	}
}
