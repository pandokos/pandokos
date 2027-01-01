//go:build recognizer

// What the recognizer says of declared names that are no ordinary names (T-2803): a report on invented sentences, with
// no bar.

package recognizer_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// The sentences where a word is a person: prose, prose in lower case, and lines that are not prose.
var (
	proseIT = []string{"Ieri %s mi ha chiamato per il referto.", "Domani passo da %s prima di cena.", "Ho scritto a %s ma non risponde.",
		"La ricetta la ritira %s venerdì.", "Senti %s, ti richiamo io.", "Con %s abbiamo fissato alle dieci.",
		"%s dice che la febbre è scesa.", "Puoi avvisare %s del cambio di orario?"}
	proseEN = []string{"Yesterday %s rang me about the report.", "I will see %s before dinner.", "I wrote to %s but got no answer.",
		"%s will collect the prescription on Friday.", "Listen %s, I will call you back.", "We agreed on ten o'clock with %s.",
		"%s says the fever is down.", "Can you tell %s that the time changed?"}
	linesIT = []string{"Contatto: %s", "Nome: %s; ruolo: madre", "| %s | 12 | confermato |", `{"contatto": "%s"}`,
		"@%s ok per domani", "Da: %s", "- %s (pomeriggio)", "%s, 18:30"}

	// The sentences where a word that is also a name is no person.
	commonUses = map[string][]string{
		"rosa":     {"La parete è color %s.", "Ho comprato una maglia %s."},
		"franco":   {"La consegna è in porto %s.", "Ti parlo in modo %s."},
		"luce":     {"È saltata la %s in cucina.", "La bolletta della %s è alta."},
		"stella":   {"Stanotte si vede una %s cadente.", "L'albergo ha una sola %s."},
		"viola":    {"Il livido è diventato %s.", "Chi %s il divieto paga."},
		"chiara":   {"La risposta è %s.", "Prefiero la birra %s."},
		"bruno":    {"Il pane è di colore %s.", "Ha i capelli di un %s scuro."},
		"speranza": {"Non perdo la %s.", "C'è ancora una %s di guarire."},
	}
)

// asked puts each word in each sentence, asks one candidate of the mark, and counts the verdicts.
func (c *container) asked(t *testing.T, mark, language, country string, words, frames []string, count map[string]int) {
	t.Helper()
	var texts []string
	var candidates [][]candidate
	for _, w := range words {
		for _, f := range frames {
			before, _, _ := strings.Cut(f, "%s")
			start := len([]rune(before))
			texts = append(texts, fmt.Sprintf(f, w))
			candidates = append(candidates, []candidate{{start, start + len([]rune(w)), mark}})
		}
	}
	for from := 0; from < len(texts); from += 32 {
		to := min(from+32, len(texts))
		a := c.analyze(t, query{Texts: texts[from:to], Candidates: candidates[from:to], Language: language, Country: country, TimeoutMS: 120000})
		for i, r := range a.Results {
			if len(r.Verdicts) != 1 {
				t.Fatalf("%d verdicts for one candidate of text %d", len(r.Verdicts), from+i)
			}
			count[r.Verdicts[0]]++
		}
	}
}

func lowered(words []string) []string {
	out := slices.Clone(words)
	for i := range out {
		out[i] = strings.ToLower(out[i])
	}
	return out
}

// TestT2803Nicknames is T-2803: the verdicts on nicknames, particles, names that are ordinary words and similar words,
// counted. Every request is answered; nothing else is asked.
func TestT2803Nicknames(t *testing.T) {
	c := start(t, startOptions{})
	shortIT := []string{"Betta", "Gigi", "Peppe", "Mimmo", "Lella", "Tonio", "Rino", "Nando", "Dedi", "Cecca", "Sandrino", "Titti"}
	severalIT := []string{"Mamma di Leo", "Zia Pina", "Nonno Beppe", "Papà di Ada", "La Signora Nina", "Zio Toto", "Nonna Ida",
		"Maestra Lilli", "Il Dottorino Gege", "Cugina Mimì"}
	handles := []string{"sofi_85", "leo.b99", "marti_x", "gio.vanni7", "dade_92", "ale.pi", "vale_mtb", "fra.nk01", "lu_cia", "nico88"}
	shortEN := []string{"Bobby", "Betsy", "Dickie", "Peggy", "Hank", "Trish", "Mum of Leo", "Aunt Pina", "Grandpa Joe",
		"Ollie", "Liz", "Maggie", "Uncle Ted", "Nana Bea", "Big Sam", "Kit", "Dot", "Gran Edie"}
	ordinary := []string{"Stella", "Capo", "Orso", "Topolino", "Cucciolo", "Gatto", "Principessa", "Doc", "Volpe", "Nano",
		"Tigre", "Bimba", "Profe", "Lupo", "Pulce", "Sole"}
	var names []string
	for w := range commonUses {
		names = append(names, w)
	}
	slices.Sort(names)

	type row struct {
		name  string
		count map[string]int
	}
	var out []row
	add := func(name string) map[string]int {
		out = append(out, row{name, map[string]int{}})
		return out[len(out)-1].count
	}
	// Known words where they are a person.
	three := func(name, language, country string, words, prose, lines []string) {
		count := add(name)
		c.asked(t, "known", language, country, words, prose, count)
		c.asked(t, "known", language, country, lowered(words), prose, count)
		c.asked(t, "known", language, country, words, lines, count)
	}
	three("known: Italian short forms", "it", "IT", shortIT, proseIT, linesIT)
	three("known: Italian names of several words", "it", "IT", severalIT, proseIT, linesIT)
	count := add("known: handles")
	c.asked(t, "known", "it", "IT", handles, proseIT, count)
	c.asked(t, "known", "en", "GB", handles, proseEN, count)
	c.asked(t, "known", "it", "IT", handles, linesIT, count)
	count = add("known: English short forms and names of several words")
	c.asked(t, "known", "en", "GB", shortEN, proseEN, count)
	c.asked(t, "known", "it", "IT", ordinary, proseIT, add("known: nicknames that are ordinary words, as the person, capital"))
	count = add("known: the same, lower case")
	c.asked(t, "known", "it", "IT", lowered(ordinary), proseIT, count)
	c.asked(t, "known", "it", "IT", lowered(ordinary), linesIT, count)

	// Names that are ordinary words, in ordinary use.
	small, capital := add("known: names that are ordinary words, ordinary use, lower case"), add("known: the same, with a capital")
	for _, w := range names {
		c.asked(t, "known", "it", "IT", []string{w}, commonUses[w], small)
		// The word begins no sentence of these: the capital is the only change.
		c.asked(t, "known", "it", "IT", []string{strings.ToUpper(w[:1]) + w[1:]}, commonUses[w], capital)
	}

	// Particles in ordinary sentences.
	particles := func(name, language, country string, uses map[string]string) {
		count := add(name)
		for w, sentence := range uses {
			c.asked(t, "known", language, country, []string{w}, []string{sentence}, count)
		}
	}
	particles("known: particles, ordinary Italian sentences", "it", "IT", map[string]string{
		"di": "Una tazza %s latte caldo.", "de": "Il treno passa %s notte.", "la": "Chiudi %s finestra.",
		"della": "La chiave %s cantina è qui.", "del": "Il tetto %s garage perde.", "da": "Arrivo %s Torino stasera.",
		"lo": "Domani %s chiamo io."})
	particles("known: particles, ordinary English sentences", "en", "GB", map[string]string{
		"of": "A cup %s warm milk.", "de": "The tour %s force went well.", "van": "The %s is parked outside.",
		"la": "She sang la, %s, la all day.", "von": "The sign said %s and nothing else.", "the": "Please close %s window."})

	// Similar words.
	frames := []string{"Ho mandato i documenti a %s ieri.", "Domani sento %s e poi ti dico.", "%s ha detto che arriva alle dieci."}
	c.asked(t, "similar", "it", "IT", []string{"Giovani", "Chiarra", "Francseco", "Alesandro", "Bianhci", "Ferarri"}, frames,
		add("similar: slips of a name"))
	c.asked(t, "similar", "en", "GB", []string{"Micheal", "Jonh", "Elizabteh", "Johsnon", "Willaims", "Robrets"}, //nolint:misspell // slips on purpose
		[]string{"I sent the papers to %s yesterday.", "I will ask %s tomorrow.", "%s said she will be here at ten."},
		add("similar: slips of an English name"))
	c.asked(t, "similar", "it", "IT", []string{"Giovanna", "Paolo", "Paola", "Mario", "Maria", "Elena"}, frames,
		add("similar: real names one slip from another"))
	one := []struct{ word, sentence string }{
		{"parco", "Ci vediamo al %s sotto casa."}, {"pietra", "Il muro è di %s viva."}, {"marmo", "Il tavolo è di %s bianco."},
		{"carta", "Serve la %s per la stampante."}, {"porta", "Chiudi la %s, per favore."}, {"sale", "Manca il %s nella pasta."},
		{"conto", "Mi porta il %s, grazie."}, {"fiore", "Sul balcone è sbocciato un %s."}, {"monte", "Il sentiero sale sul %s."},
		{"latte", "Il %s è finito."}, {"notte", "Ha tossito tutta la %s."},
	}
	small, capital = add("similar: ordinary words one slip from a name, lower case"), add("similar: the same, with a capital")
	for _, x := range one {
		c.asked(t, "similar", "it", "IT", []string{x.word}, []string{x.sentence}, small)
		c.asked(t, "similar", "it", "IT", []string{strings.ToUpper(x.word[:1]) + x.word[1:]}, []string{x.sentence}, capital)
	}
	c.running(t)

	text := fmt.Sprintf("%s\n%-66s %6s %6s %6s\n", machine(), "asked", "name", "miss", "not")
	data := map[string]map[string]int{}
	for _, r := range out {
		text += fmt.Sprintf("%-66s %6d %6d %6d\n", r.name, r.count["name"], r.count["misspelled"], r.count["not_a_name"])
		data[r.name] = r.count
	}
	report(t, "T2803", text, data)
}
