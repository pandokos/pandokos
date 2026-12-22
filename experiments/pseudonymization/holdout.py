"""Material of the final test. Written before the rules and not to be read while writing them."""

FIRST = {
    "common": "Andrea Francesca Roberto Laura Marta Daniele Monica Gianluca Sofia Luigi Barbara Fabio Anna Giorgio Irene Massimo Eleonora Carlo Veronica Domenico".split(),
    "word": "Gemma Primo Diamante Asia Grazia Chiara Fortunata Santo Olivia Sole".split(),
    "foreign": "Ahmed Olena Florin Jiahao Adaeze Mariam Zoran Sunita Kwame Ioana".split(),
    "short": "Vale Beppe Cinzi Giuly Totò Mimmo Isa Max Ro Fede".split(),
}
LAST = ["Mancini", "Conti", "De Angelis", "Lo Bianco", "Riva", "Di Giacomo", "Bondarenko", "Al Masri", "Sorrentino", "Cattaneo", "D'Agostino", "Dalla Costa", "Serra", "Longo", "Fiore", "Pace", "Bellini", "Munteanu", "Basile", "Croce"]
STREET = ["via Verdi", "Via Giovanni Pascoli", "corso Francia", "piazza San Marco", "viale Europa", "vicolo Stretto", "strada comunale delle Fornaci", "largo della Pace", "V. Leopardi", "P.zza Garibaldi", "borgo San Lorenzo", "via I Maggio", "località Le Querce", "calle dei Fabbri", "via Monte Grappa"]
CITY = ["Trieste", "Pescara", "10121 Torino", "Siena (SI)", "Parma", "Reggio Calabria", ""]
NUMBER = ["{n}", "{n}/C", "nr. {n}", "{n} interno 4", "{n}, piano 2", "{n}"]

PERSON = [
    "buondì, qui {P}, chiedo di rinviare il collaudo", "risponde {G}, la figlia di {G}", "la polizza è a nome di {P}", "sono {G}!mi sente?",
    "{G} arriva tardi, iniziate pure", "posso mandare {G} con la delega?", "la prenotazione {S} è confermata?", "l'idraulico {S} non è ancora passato",
    "{P}", "{P} e {P}", "è per {P}, taglia 40", "chiedo per {G}, mio cugino", "Intestatario: {P}", "Nome {G}, cognome {S}", "{G} ha scordato gli occhiali da voi",
    "ho parlato con {G} e poi con {G}, versioni diverse", "il prof. {S} riceve domani?", "ringrazi {G} da parte mia", "x {G} solo acqua naturale",
    "{P} classe 1980, prima visita", "{G} e io veniamo alle 8", "ieri {G} nn c'era", "firmato {P}", "Alla c.a. di {P}, amministratore.",
    "è {G} che paga, non {G}", "l'auto l'ha portata {P} stamane", "da {G}: arrivo tra 5 minuti", "ditta {S}, siamo sotto casa", "come sta {G}?", "{S} {G}, abbonamento annuale",
]
ADDRESS = ["l'appuntamento è in {A}", "consegna: {A}", "{A}", "vivo in {A} da un anno", "sede legale {A}", "{P}, {A}", "la buca davanti a {A} è pericolosa", "mi trova in {A}, chieda di {G}", "da {A} alla stazione quanto ci vuole?", "il ritiro lo fate in {A}?", "cambio residenza: {A}", "sono fermo in {A} con la gomma a terra"]
STRUCTURED = ["chiamate il {T}", "whatsapp {T} ({G})", "{T}", "la mia email: {E}", "{E}", "rispondete a {E} e non a me", "cod. fisc. {C}", "{C}", "{C} {P}", "IBAN {I}", "{I}", "accredito a {P} su {I}"]
NEGATIVE = ["la gemma dell'anello si è staccata", "primo piano, porta a destra", "che pace in questo posto", "il fiore è appassito", "grazie, a presto", "la croce rossa è già arrivata", "c'è il sole ma fa freddo", "arrivo subito", "Annullo", "Conferma", "Sera", "Ore 7:45", "sabato no", "19.30", "quanto costa la spedizione?", "vorrei il.preventivo", "non funziona..riprovo dopo", "La cliente ha ritirato ieri", "il ragazzo delle consegne è gentile", "Signora buonasera", "Imodium o Enterogermina?", "sindrome di Down, serve un certificato?", "Chiuso il lunedì, 9:00-13:00 gli altri giorni", "domani sono a Napoli", "è un santo a sopportarmi", "su Amazon costa meno", "Riassumi il testo e rispondi con un elenco.", '{"esito":"ok","tentativi":2}', "il primo maggio siete aperti?", "ho i conti da pagare"]
