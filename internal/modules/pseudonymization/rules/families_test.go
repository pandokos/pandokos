package rules

import "testing"

// TestRuleFamilies is T-1869: one table for each family of rules.
func TestRuleFamilies(t *testing.T) {
	families := map[string][]ruleCase{
		"particles": {
			{"domani passa Mario De Luca", nil, []want{{"Mario", 13, Name}, {"De", 19, Name}, {"Luca", 22, Name}}},
			{"la pratica di Maria Di Stefano è pronta", nil, []want{{"Maria", 14, Name}, {"Di", 20, Name}, {"Stefano", 23, Name}}},
			{"ha scritto luca de rossi ieri", []hinted{{"de rossi", 0.9}}, []want{{"luca", 11, Name}, {"de", 16, Name}, {"rossi", 19, Name}}},
			{"parlo di Rossi e di Bianchi", nil, []want{{"Rossi", 9, Name}, {"Bianchi", 20, Name}}},
			{"il fascicolo di Anna La Rosa", nil, []want{{"Anna", 16, Name}, {"La", 21, Name}, {"Rosa", 24, Name}}},
			{"VIENE MARIO DE LUCA", nil, []want{{"MARIO", 6, Name}, {"DE", 12, Name}, {"LUCA", 15, Name}}},
		},
		"apostrophes": {
			{"la signora D'Angelo aspetta", nil, []want{{"D", 11, Name}, {"Angelo", 13, Name}}},
			{"ha chiamato paolo d’angelo", nil, []want{{"d", 18, Name}, {"angelo", 22, Name}}},
			{"il contratto Dell'Olio", nil, []want{{"Dell", 13, Name}, {"Olio", 18, Name}}},
			{"una bottiglia dell'olio buono", nil, nil},
			{"sono l'amico d'amico", nil, nil},
			{"ho sentito D’Errico stamattina", nil, []want{{"D", 11, Name}, {"Errico", 15, Name}}},
		},
		"titles and labels": {
			{"il dott. Verdi arriva domani", nil, []want{{"Verdi", 9, Name}}},
			{"buongiorno, mi chiamo gianna", nil, []want{{"gianna", 22, Name}}},
			{"contratto intestato a: Neri Poli", nil, []want{{"Neri", 23, Name}, {"Poli", 28, Name}}},
			{"cognome: porta", nil, []want{{"porta", 9, Name}}},
			{"l'avv. ha detto di no", nil, nil},
			{"per conto di Lo Greco, grazie", nil, []want{{"Lo", 13, Name}, {"Greco", 16, Name}}},
			{"Sig.ra Elena Van Der Berg, piano 2", nil, []want{{"Elena", 7, Name}, {"Van", 13, Name}, {"Der", 17, Name}, {"Berg", 21, Name}}},
			{"il dottore che ho sentito", nil, nil},
		},
		"streets": {
			{"abito in via Roma 12, scala B, interno 3, 20100 Milano (MI)", nil, []want{{"via", 9, Address}, {"Roma", 13, Address}, {"12", 18, Address}, {"scala", 22, Address}, {"B", 28, Address}, {"interno", 31, Address}, {"3", 39, Address}, {"20100", 42, Address}, {"Milano", 48, Address}, {"MI", 56, Address}}},
			{"spedire a Corso Garibaldi n. 45/A", nil, []want{{"Corso", 10, Address}, {"Garibaldi", 16, Address}, {"n", 26, Address}, {"45", 29, Address}, {"A", 32, Address}}},
			{"ci vediamo in piazza della Libertà", nil, []want{{"piazza", 14, Address}, {"della", 21, Address}, {"Libertà", 27, Address}}},
			{"sto in via delle rose 7", nil, []want{{"via", 7, Address}, {"delle", 11, Address}, {"rose", 17, Address}, {"7", 22, Address}}},
			{"V.le dei Mille 3 bis - 00100 Roma", nil, []want{{"V", 0, Address}, {"le", 2, Address}, {"dei", 5, Address}, {"Mille", 9, Address}, {"3", 15, Address}, {"bis", 17, Address}, {"00100", 23, Address}, {"Roma", 29, Address}}},
			{"località Ponte Nuovo km 4", nil, []want{{"località", 0, Address}, {"Ponte", 10, Address}, {"Nuovo", 16, Address}, {"km", 22, Address}, {"4", 25, Address}}},
			{"consegna a Borgo Vecchio 8", []hinted{{"Borgo Vecchio", 0.8}}, []want{{"Borgo", 11, Address}, {"Vecchio", 17, Address}, {"8", 25, Address}}},
			{"la strada è chiusa per lavori", nil, nil},
			{"in via Aurelia, 8, terzo piano", []hinted{{"Aurelia", 0.6}}, []want{{"via", 3, Address}, {"Aurelia", 7, Address}, {"8", 16, Address}}},
		},
		"a word with a digit": {
			{"codice AB12CD per Mario", []hinted{{"AB12CD", 0.99}, {"Mario", 0.99}}, []want{{"Mario", 18, Name}}},
			{"lotto x99 e utente u1234", []hinted{{"x99", 0.9}, {"u1234", 0.9}}, nil},
			{"rif. maria2 di Maria", []hinted{{"maria2", 0.9}}, []want{{"di", 12, Name}, {"Maria", 15, Name}}},
		},
		"all capitals": {
			{"MARIA ROSSI HA CHIAMATO", nil, []want{{"MARIA", 0, Name}, {"ROSSI", 6, Name}}},
			{"LA PORTA È ROTTA", nil, nil},
			{"SIG. CONTI IN ARRIVO", nil, []want{{"CONTI", 5, Name}}},
			{"ROSA CONTI ASPETTA", nil, nil},
		},
		"ambiguous words": {
			{"ho chiuso la porta", nil, nil},
			{"ho chiuso la porta", []hinted{{"porta", 0.2}}, []want{{"porta", 13, Name}}},
			{"la signora Porta ha chiamato", nil, []want{{"Porta", 11, Name}}},
			{"ha chiamato Marco Porta", nil, []want{{"Marco", 12, Name}, {"Porta", 18, Name}}},
			{"una rosa bianca", nil, nil},
			{"arriva Gioia Conti", nil, []want{{"Gioia", 7, Name}, {"Conti", 13, Name}}},
			{"che gioia vederti", nil, nil},
			{"ieri Serra non c'era", nil, []want{{"Serra", 5, Name}}},
			{"Serra", nil, nil},
			{"si chiama chiara", nil, nil},
			{"l'acqua è chiara", nil, nil},
			{"la luce di bari è bella", nil, nil},
		},
		"dates and times": {
			{"appuntamento il 12/03/2026 alle 15:30", []hinted{{"12/03/2026", 0.99}, {"15:30", 0.99}}, nil},
			{"nato il 3 marzo 1980", []hinted{{"3 marzo 1980", 0.9}}, []want{{"marzo", 10, Name}}},
			{"ci sentiamo lunedì mattina", nil, nil},
		},
	}
	l := tableLists(t)
	for name, cases := range families {
		t.Run(name, func(t *testing.T) { checkCases(t, l, cases) })
	}
}
