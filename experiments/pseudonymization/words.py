"""Invented material of the corpus. Nothing here comes from a real conversation.

Every pool has two halves, `tuning` and `test`, with no element in common.
"""

FIRST = {
    "tuning": {
        "common": "Giulia Tommaso Federico Martina Matteo Raffaele Simone Teresa Valentina Vincenzo Ilaria Riccardo Camilla Nicola Silvia Paolo Roberta Stefano Claudia Emanuele".split(),
        "word": "Rosa Gioia Aurora Celeste Alba Perla Marina Fiore Letizia Libero".split(),
        "foreign": "Yasmine Svitlana Ionut Fatima Chukwuemeka Priyanka Ayoub Xhensila Dragan Mei".split(),
        "short": "Fra Edo Titti Pinuccio Nico Gabri Lea Ugo Bea Ivo".split(),
    },
    "test": {
        "common": "Beatrice Davide Elena Lorenzo Noemi Pasquale Sara Giuseppe Alberto Cristina Filippo Margherita Antonio Patrizia Michele Lucia Enrico Caterina Salvatore Debora".split(),
        "word": "Viola Stella Vittoria Allegra Bianca Serena Speranza Leone Angelo Azzurra".split(),
        "foreign": "Mohamed Oleksandr Mihaela Wei Thiago Amina Bogdan Ngozi Kateryna Rajesh".split(),
        "short": "Ale Peppe Lollo Sofi Mariolino Teo Ada Gio Pia Eli".split(),
    },
}

LAST = {
    "tuning": ["Lombardi", "Marchetti", "De Santis", "Lo Russo", "Caputo", "Di Stefano", "Kovalenko", "El Amrani", "Greco", "Palumbo", "D'Angelo", "Della Valle", "Monti", "Fabbri", "Porta", "Sala", "Bruno", "Popescu", "Testa", "Guerra"],
    "test": ["Barbieri", "Colombo", "De Luca", "La Rocca", "Gatti", "Di Marco", "Shevchenko", "Ben Salah", "Moretti", "Piras", "D'Amico", "Dal Pozzo", "Fontana", "Villa", "Costa", "Rinaldi", "Ferrero", "Ionescu", "Leone", "Bassi"],
}

STREET = {
    "tuning": ["via Garibaldi", "Via Dante Alighieri", "corso Vittorio Emanuele", "piazza San Nicola", "viale della Repubblica", "vico II Carmine", "strada provinciale 231 km", "largo Aldo Moro", "V.le Kennedy", "p.zza Cavour", "contrada Torre Vecchia", "via dei Mille", "loc. Pian del Lago", "traversa Marconi", "lungomare Colombo"],
    "test": ["via Mazzini", "Via Alessandro Volta", "corso Umberto I", "piazza Sant'Agostino", "viale dei Tigli", "vicolo del Forno", "strada statale 16 km", "largo Donatori di Sangue", "C.so Italia", "P.za Matteotti", "contrada Fonte Nuova", "via XXV Aprile", "fraz. Borgo Alto", "salita Santa Lucia", "via 4 Novembre"],
}
CITY = {
    "tuning": ["Bologna", "Cuneo", "40121 Bologna", "Lecce (LE)", "Rimini", "Sassari", ""],
    "test": ["Verona", "Pisa", "37121 Verona", "Terni (TR)", "Ancona", "Catanzaro", "", ""],
}
NUMBER = {
    "tuning": ["{n}", "{n}/B", "n. {n}", "{n} int 3", "{n}"],
    "test": ["{n}", "{n}/a", "n° {n}", "{n} scala C interno 7", "{n}", "{n} bis"],
}

# {P} full name, {G} first name, {S} surname. Trades differ on purpose: dentist, plumber, gym, school, shop.
PERSON = {
    "tuning": [
        "Salve, sono {P}, volevo disdire la lezione di giovedì", "ciao sono {G} il fratello di {G}", "può preparare la fattura a nome {P}?",
        "sn il marito di {G}, passo io a ritirare", "{G} ha perso la chiave del cancello", "{G} e {G} arrivano insieme alle 5",
        "l'abbonamento di {P} scade domani", "ho lasciato il pacco a {G} al secondo piano", "{P} viene al posto mio",
        "allora {G} sta molto meglio, grazie", "per {G} va bene anche la taglia M", "scusi x il disturbo, sn {P}",
        "{G} nn riesce a entrare nel portale", "chieda pure alla sig.ra {S}", "{P}", "Per {P}", "si certo,{G}!a dopo",
        "{P} 42 anni, ginocchio operato", "Nome: {G}\nCognome: {S}", "mi ha chiamato il geometra {S} stamattina",
        "ok 15:30 {P}", "le passo {G} che le spiega meglio", "il corso lo fanno {P} e {P}", "ha parlato con {G}?",
        "devo iscrivere {P} al torneo", "da parte di {G} e famiglia tanti auguri",
        "Gentile dott. {S}, le scrivo per conto di {P}.", "{G}: ho finito\n{G}: arrivo", "non è {G} ma {G} che ha chiamato",
        "la caldaia è intestata a {P}, io sono l'inquilino",
    ],
    "test": [
        "Buonasera sono {P}, avrei bisogno di spostare la prova", "sono la zia di {G}", "il preventivo va intestato a {P}",
        "sn {G},ho il motorino fermo", "{G} si è fatto male al polso in palestra", "possono venire {G} e {G} al posto nostro?",
        "la tessera di {P} non funziona", "ha già pagato {G} ieri sera", "delego {P} al ritiro",
        "con {G} tutto a posto, grazie mille", "{G} preferisce la mattina", "x favore avvisi {P}",
        "{G} dice ke il lavandino perde ancora", "cerco l'avvocato {S}", "{P}", "per {P} grazie", "ciao!{G} viene o no?",
        "{P}, 9 anni, prima volta", "cognome {S} nome {G}", "la maestra {S} mi ha detto di scrivere qui",
        "va bene lunedi {P}", "parlo a nome di {G}, sono la vicina", "Prenoto per due: {P} e {P}", "ma {G} lo sa?",
        "vorrei il certificato di {P} per la scuola", "saluti da {G}",
        "Spett.le studio {S}, in allegato i documenti di {P}.", "[ore 9] {G}: ci siete?\n[ore 9] {G}: sì", "ho confuso {G} con {G}, scusate",
        "il contratto della luce è di {P} ma ci abito io", "io e {G} ci siamo separati, scriva solo a me", "{G}... quanto manca?",
    ],
}
ADDRESS = {
    "tuning": ["abitiamo in {A}", "l'indirizzo è {A}", "può consegnare in {A}?", "la fattura va intestata a {P}, {A}", "ci siamo trasferiti in {A} da poco", "{A}", "il guasto è in {A}, citofono {S}", "vengo da {A}, quanto ci metto?", "Residente in {A}.", "mandate il tecnico a {A} dopo le 18", "la casa di {G} è in {A}", "ritiro in {A} o spedizione?"],
    "test": ["sto in {A}", "spedite a {A} per cortesia", "ci vediamo davanti a {A}", "{P}\n{A}", "la perdita è in {A} al terzo piano", "indirizzo di consegna: {A}", "ho cambiato casa, ora sono in {A}", "il negozio di {A} è chiuso?", "passate da {A}, suonate {S}", "Domicilio: {A}", "mio figlio {G} abita in {A}", "ok allora {A} alle 10"],
}
STRUCTURED = {
    "tuning": ["il mio numero è {T}", "mi chiami al {T} dopo pranzo", "{T}", "scrivetemi a {E}", "{E}", "la mail di {G} è {E}", "codice fiscale {C}", "{C}", "CF di {P}: {C}", "bonifico su {I}", "{I}", "ecco l'iban: {I} intestato a {P}"],
    "test": ["cell {T}", "se non rispondo provi {T}", "{T} {G}", "mandi tutto a {E} grazie", "{E}", "ho sbagliato mail, quella giusta è {E}", "il c.f. è {C}", "{C}", "{P} {C}", "rimborso qui: {I}", "{I}", "l'iban di {G} è {I}"],
}
NEGATIVE = {
    "tuning": ["la parete è diventata rosa", "che gioia sapere che è tutto risolto!", "partiamo all'alba", "grazie mille e buona serata", "quando aprite?", "ok perfetto a domani", "Perfetto", "Prenoto", "siamo in ferie, rientriamo lunedì", "serve un tubo da mezzo pollice", "Ore 9:00", "10:20", "sì", "mi richiama lei?", "il codice non funziona", "domenica siete aperti?", "ha preso l'antibiotico per 5 giorni", "il dottore ha detto di aspettare", "Buongiorno", "Pomeriggio", "la porta non chiude bene", "..va bene..allora a dopo", "vorrei la.fattura per favore", "Moment e Oki non vanno presi insieme", "il test di Coombs è negativo", "Orari: lunedì e mercoledì 9-13, venerdì 15-18", "andiamo a Firenze nel weekend", "quanto costa la revisione?", "Sei un assistente cortese e conciso.", '{"slot":"2027-01-12T10:00","tipo":"controllo"}'],
    "test": ["la stella sull'albero si è rotta", "vittoria! ha smesso di perdere", "il vestito viola è disponibile?", "serve una costa di sedano", "abbiamo visto un leone allo zoo", "la fontana del parco è spenta", "Disponibilità", "Confermo", "Mattina", "Ore 18", "17'30", "ok ok", "Dottoressa buongiorno", "La signora ha già pagato", "il bambino ha 38 e mezzo", "mia figlia ha la tosse", "Mercoledì invece?", "No grazie..già fatto", "ho visto il.messaggio adesso", "il morbo di Parkinson è ereditario?", "Aulin e Brufen insieme no", "Aperto dal martedì al sabato 8:30-12:30", "torno da Milano domani", "quanto viene il cambio gomme?", "Rispondi in italiano e chiama lo strumento di prenotazione.", '{"stato":"confermato","durata":45}', "Su Google risultate aperti", "il due marzo", "Scusami, 18.00", "Per oggi non riesco"],
}
