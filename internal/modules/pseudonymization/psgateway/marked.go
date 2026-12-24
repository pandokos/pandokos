package psgateway

import "strings"

// segment is a stretch of a text: protect says that it is given to the rules.
type segment struct {
	text    string
	protect bool
}

// marked divides a text at the markers of a code and drops them. ok is false for a marker without its other one.
func marked(text, code string) (out []segment, ok bool) {
	open, end := "<<pandokos:"+code+":protect>>", "<<pandokos:"+code+":end>>"
	for {
		i := strings.Index(text, open)
		before := text
		if i >= 0 {
			before = text[:i]
		}
		if strings.Contains(before, end) {
			return nil, false
		}
		if before != "" {
			out = append(out, segment{text: before})
		}
		if i < 0 {
			return out, true
		}
		text = text[i+len(open):]
		j := strings.Index(text, end)
		if j < 0 || strings.Contains(text[:j], open) {
			return nil, false
		}
		out = append(out, segment{text: text[:j], protect: true})
		text = text[j+len(end):]
	}
}
