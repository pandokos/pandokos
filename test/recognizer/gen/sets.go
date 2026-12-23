package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The sets the recognizer is measured on. Each is written from a fixed seed, so a run writes the same bytes.
// The styles of a message and the shares of the forms of a name are those of the generator of the prototype's
// corpus.

var sets = map[string]func() ([]row, error){
	"final":     finalSet,
	"long":      longSet,
	"medical":   medicalSet,
	"alphabets": alphabetSet,
}

// lines is the content of the file of a set.
func lines(set string) ([]byte, error) {
	rows, err := sets[set]()
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	for _, r := range rows {
		line, err := marshal(r)
		if err != nil {
			return nil, err
		}
		out.Write(line)
	}
	return out.Bytes(), nil
}

func write(set string) error {
	b, err := lines(set)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "corpus", set+".jsonl"), b, 0o644) // #nosec G306 -- a file of the repository
}

type tagged struct {
	Name string   `json:"name"`
	Tags []string `json:"tags"`
}

// material is final/material.json: what the sentences of the final set are made of.
type material struct {
	First   []tagged `json:"first"`
	Last    []tagged `json:"last"`
	Streets []string `json:"streets"`
	Towns   []string `json:"towns"`
	Person  []string `json:"person"`
	Address []string `json:"address"`
	None    []string `json:"none"`
	Long    []string `json:"long"`
}

func readMaterial() (material, error) {
	var m material
	b, err := os.ReadFile(filepath.Join(dir, "final", "material.json"))
	if err != nil {
		return m, err
	}
	return m, json.Unmarshal(b, &m)
}

type filler struct {
	m material
	r *rand.Rand
}

func (f filler) pick(s []string) string { return s[f.r.IntN(len(s))] }
func (f filler) chance(p float64) bool  { return f.r.Float64() < p }

// person is the two names of one invented person, with the classes they belong to.
type person struct {
	first, last string
	kind        string
	lastTags    []string
}

// person draws a first name with the shares of the four kinds, and any surname. The material marks the first
// names that are ordinary words "common"; the tables call them "word", and "common" the names with no mark.
func (f filler) person() person {
	kind, mark := "short", "nick"
	switch n := f.r.IntN(100); {
	case n < 45:
		kind, mark = "common", ""
	case n < 65:
		kind, mark = "word", "common"
	case n < 82:
		kind, mark = "foreign", "foreign"
	}
	var names []string
	for _, t := range f.m.First {
		if (mark == "" && len(t.Tags) == 0) || (len(t.Tags) > 0 && t.Tags[0] == mark) {
			names = append(names, t.Name)
		}
	}
	last := f.m.Last[f.r.IntN(len(f.m.Last))]
	p := person{first: f.pick(names), last: last.Name, kind: kind}
	for _, t := range last.Tags {
		p.lastTags = append(p.lastTags, "surname-"+t)
	}
	return p
}

// slip swaps one pair of letters, as when typing fast.
func (f filler) slip(v string) string {
	r := []rune(v)
	var spots []int
	for i := 1; i < len(r)-2; i++ {
		if unicode.IsLetter(r[i]) && unicode.IsLetter(r[i+1]) && r[i] != r[i+1] {
			spots = append(spots, i)
		}
	}
	if len(spots) == 0 {
		return v
	}
	i := spots[f.r.IntN(len(spots))]
	r[i], r[i+1] = r[i+1], r[i]
	return string(r)
}

// name is one mention of p: G the first name, S the surname, P both.
func (f filler) name(p person, slot byte) (string, []string) {
	var v string
	var tags []string
	switch slot {
	case 'G':
		v, tags = p.first, []string{p.kind, "first"}
	case 'S':
		v, tags = p.last, append([]string{"surname"}, p.lastTags...)
	default:
		form := "full"
		v = p.first + " " + p.last
		if f.chance(.3) {
			v, form = p.last+" "+p.first, "surname-first"
		}
		tags = append([]string{p.kind, form}, p.lastTags...)
		if f.chance(.12) {
			v = strings.Replace(v, p.last, strings.ToLower(p.last), 1)
			tags = append(tags, "surname-lower")
		}
	}
	if f.chance(.04) {
		v, tags = f.slip(v), append(tags, "typo")
	}
	return v, tags
}

func (f filler) address() (string, []string) {
	v := f.pick(f.m.Streets)
	tags := []string{}
	if f.chance(.88) {
		number := f.pick([]string{"%d", "%d", "%d/A", "n. %d", "%d scala B", "%d, interno 3"})
		v += f.pick([]string{" ", " ", ", "}) + fmt.Sprintf(number, 1+f.r.IntN(180))
	} else {
		tags = append(tags, "no-number")
	}
	town := f.pick(f.m.Towns)
	switch f.r.IntN(7) {
	case 0:
		return v, tags
	case 1:
		town = fmt.Sprintf("%05d %s", 10000+10*f.r.IntN(8999), town)
	case 2:
		town += " (" + strings.ToUpper(string([]rune(strings.ReplaceAll(town, "'", ""))[:2])) + ")"
	}
	return v + f.pick([]string{", ", " ", " - "}) + town, tags
}

var slot = regexp.MustCompile(`\{([PGSA])([0-9]*)\}`)

// fill puts values in the places of template. Places with a number are one person, or one address, for the whole
// text: {P2}, {G2} and {S2} are the full name, the first name and the surname of the second. A place with no number
// is someone new each time.
func (f filler) fill(template string) (string, []entity) {
	var text strings.Builder
	entities := []entity{}
	people := map[string]person{}
	addresses := map[string]string{}
	at, from := 0, 0
	for _, m := range slot.FindAllStringSubmatchIndex(template, -1) {
		text.WriteString(template[from:m[0]])
		at += utf8.RuneCountInString(template[from:m[0]])
		from = m[1]
		kind, n := template[m[2]], template[m[4]:m[5]]
		e := entity{Start: at, Label: "person"}
		var v string
		if kind == 'A' {
			e.Label = "address"
			v, e.Tags = f.address()
			if n != "" {
				if old, ok := addresses[n]; ok {
					v, e.Tags = old, []string{}
				}
				addresses[n] = v
			}
		} else {
			p, ok := people[n]
			if !ok || n == "" {
				p = f.person()
				people[n] = p
			}
			v, e.Tags = f.name(p, kind)
		}
		at += utf8.RuneCountInString(v)
		e.End = at
		entities = append(entities, e)
		text.WriteString(v)
	}
	text.WriteString(template[from:])
	return text.String(), entities
}

// finalSet is the gate's set: the sentences of the material, each many times with other values.
func finalSet() ([]row, error) {
	m, err := readMaterial()
	if err != nil {
		return nil, err
	}
	f := filler{m, rand.New(rand.NewPCG(16, 2))} // #nosec G404 -- the same corpus on every run
	var rows []row
	seen := map[string]bool{}
	for _, t := range []struct {
		sentences []string
		count     int
	}{{m.Person, 1080}, {m.Address, 1100}, {m.None, 300}} {
		for i := range t.count {
			text, entities := f.fill(t.sentences[i%len(t.sentences)])
			style := "as-written"
			switch n := f.r.IntN(100); {
			case n >= 96:
				style = "upper"
			case n >= 55:
				style = "lower"
			}
			changed := text
			switch style {
			case "lower":
				changed = strings.ToLower(text)
			case "upper":
				changed = strings.ToUpper(text)
			}
			if utf8.RuneCountInString(changed) != utf8.RuneCountInString(text) {
				changed, style = text, "as-written"
			}
			if !seen[changed] {
				seen[changed] = true
				rows = append(rows, row{Text: changed, Style: style, Entities: entities})
			}
		}
	}
	f.r.Shuffle(len(rows), func(i, j int) { rows[i], rows[j] = rows[j], rows[i] })
	for i := range rows {
		rows[i].ID = fmt.Sprintf("final-%04d", i)
	}
	return rows, nil
}

// longSet is 20 texts of about 1,500, 6,000 and 15,000 characters: one, four and ten of the long texts of the
// material, one after the other, each with its own people. They keep their capitals.
func longSet() ([]row, error) {
	m, err := readMaterial()
	if err != nil {
		return nil, err
	}
	f := filler{m, rand.New(rand.NewPCG(16, 3))} // #nosec G404 -- the same corpus on every run
	var rows []row
	for _, size := range []struct {
		name  string
		texts int
	}{{"1500", 1}, {"6000", 4}, {"15000", 10}} {
		for i := range 20 {
			r := row{ID: fmt.Sprintf("long-%s-%02d", size.name, i), Style: "as-written", Entities: []entity{}}
			var text strings.Builder
			at := 0
			for k := range size.texts {
				if k > 0 {
					text.WriteString("\n\n")
					at += 2
				}
				part, entities := f.fill(m.Long[(i+k)%len(m.Long)])
				for _, e := range entities {
					e.Start, e.End = e.Start+at, e.End+at
					r.Entities = append(r.Entities, e)
				}
				text.WriteString(part)
				at += utf8.RuneCountInString(part)
			}
			r.Text = text.String()
			rows = append(rows, r)
		}
	}
	return rows, nil
}

var (
	substances = []string{"paracetamolo", "ibuprofene", "amoxicillina", "metformina", "ramipril", "atorvastatina", "omeprazolo",
		"levotiroxina", "warfarin", "cardioaspirina", "bisoprololo", "salbutamolo", "cortisone", "insulina", "tachipirina",
		"azitromicina", "sertralina", "lorazepam", "furosemide", "eparina", "nimesulide", "cetirizina", "pantoprazolo",
		"amlodipina", "metotrexato", "clopidogrel", "vitamina D", "ferro", "acido folico", "melatonina"}
	conditions = []string{"diabete di tipo 2", "ipertensione", "asma", "celiachia", "emicrania", "artrite reumatoide",
		"ipotiroidismo", "gastrite", "bronchite", "psoriasi", "fibromialgia", "insufficienza renale", "fibrillazione atriale",
		"morbo di Crohn", "morbo di Parkinson", "malattia di Alzheimer", "tiroidite di Hashimoto", "sindrome di Sjögren",
		"sindrome del tunnel carpale", "fuoco di Sant'Antonio", "ernia iatale", "allergia al nichel", "anemia", "cistite",
		"sinusite", "glaucoma", "osteoporosi", "epatite B", "febbre da fieno", "sclerosi multipla"}
	medical = []string{
		"posso prendere {S} se ho {C}?", "ho {C} e il medico mi ha dato {S}", "{S} va presa a stomaco pieno?", "soffro di {C} da anni, che faccio?",
		"Da ieri ho smesso {S} e la {C} è peggiorata", "Con {C} posso fare il vaccino?", "mi serve la ricetta di {S}, è finita",
		"{S}, una compressa dopo cena", "Terapia prescritta: {S} per {C}.", "{C}: l'esenzione vale anche per le analisi?",
		"la nonna ha {C} e prende {S} la mattina", "si possono prendere insieme {S} e {S}?", "Referto: {C} in fase iniziale",
		"Allergia a {S}, segnatelo per favore", "per {C} meglio {S} o {S}?", "{S} mi dà sonnolenza, è normale?",
		"Oggetto: rinnovo piano terapeutico per {C}", "{C} e gravidanza, ci sono rischi con {S}?", "ho saltato una dose di {S}",
		"il dosaggio di {S} è da 500 mg o da 1000?",
	}
)

var place = regexp.MustCompile(`\{([SC])\}`)

// medicalSet is 300 sentences with medicines and diseases and no name: whatever is marked in them is harmless.
func medicalSet() ([]row, error) { //nolint:unparam // the signature of the sets
	r := rand.New(rand.NewPCG(16, 4)) // #nosec G404 -- the same corpus on every run
	var rows []row
	seen := map[string]bool{}
	for i := 0; len(rows) < 300; i++ {
		text := place.ReplaceAllStringFunc(medical[i%len(medical)], func(p string) string {
			if p == "{S}" {
				return substances[r.IntN(len(substances))]
			}
			return conditions[r.IntN(len(conditions))]
		})
		style := "as-written"
		if r.IntN(100) >= 60 {
			style, text = "lower", strings.ToLower(text)
		}
		if !seen[text] {
			seen[text] = true
			rows = append(rows, row{ID: fmt.Sprintf("medical-%03d", len(rows)), Text: text, Style: style, Entities: []entity{}})
		}
	}
	return rows, nil
}

var (
	writings = []struct {
		tag         string
		first, last []string
		between     string
	}{
		{"cyrillic", []string{"Оксана", "Дмитрий", "Наталія", "Андрей", "Ирина", "Богдан", "Светлана", "Микола"},
			[]string{"Петренко", "Соколов", "Коваленко", "Иванова", "Мельник", "Захарченко", "Орлова", "Ткачук"}, " "},
		{"greek", []string{"Ελένη", "Γιώργος", "Δήμητρα", "Νίκος", "Κατερίνα", "Σταύρος", "Ιωάννα", "Πέτρος"},
			[]string{"Παπαδοπούλου", "Νικολαΐδης", "Γεωργίου", "Οικονόμου", "Βασιλείου", "Αντωνίου", "Καραγιάννη", "Μακρής"}, " "},
		{"arabic", []string{"ليلى", "يوسف", "فاطمة", "كريم", "مريم", "عمر", "هدى", "طارق"},
			[]string{"الحداد", "المصري", "النجار", "الخطيب", "العلوي", "الصالح", "بنعلي", "الفاسي"}, " "},
		{"han", []string{"伟", "芳", "娜", "敏", "静", "磊", "军", "丽华"},
			[]string{"王", "李", "张", "刘", "陈", "杨", "黄", "周"}, ""},
	}
	foreignSentences = []string{"Sono {N}, chiamo per la mia pratica", "la prenotazione è a nome di {N}", "{N}", "può richiamare {N} domani?",
		"Intestatario: {N}", "ho parlato con {N} allo sportello", "Buongiorno, mi chiamo {N} e vorrei un appuntamento", "il pacco è per {N}, terzo piano",
		"{N} ha firmato il modulo ieri", "delego {N} al ritiro dei documenti"}
)

// alphabetSet is 200 messages in Italian with a name written in another alphabet, 50 in each of four.
func alphabetSet() ([]row, error) { //nolint:unparam // the signature of the sets
	r := rand.New(rand.NewPCG(16, 5)) // #nosec G404 -- the same corpus on every run
	var rows []row
	for _, w := range writings {
		for i := range 50 {
			before, after, _ := strings.Cut(foreignSentences[i%len(foreignSentences)], "{N}")
			name := w.last[r.IntN(len(w.last))]
			switch first := w.first[r.IntN(len(w.first))]; {
			case w.between == "": // the family name comes first and nothing separates the two
				name += first
			case i%5 == 4:
				name = first
			default:
				name = first + w.between + name
			}
			start := utf8.RuneCountInString(before)
			rows = append(rows, row{ID: fmt.Sprintf("alphabets-%s-%02d", w.tag, i), Text: before + name + after, Style: "as-written",
				Entities: []entity{{Start: start, End: start + utf8.RuneCountInString(name), Label: "person", Tags: []string{w.tag}}}})
		}
	}
	return rows, nil
}
