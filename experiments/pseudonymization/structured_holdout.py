"""The second set of sentences, key names and labels, for the measure parts of the structured corpus. Like
holdout.py, it is not to be read while writing the patterns. No sentence, key or label is in structured_corpus.py."""

SENTENCES = {
    "email": [
        "per la ricevuta scrivete pure a {v} entro domani", "ho cambiato casella, ora uso {v} per tutto", "il preventivo va inoltrato a {v} come sempre",
        "non leggo più la vecchia posta quindi mandate a {v} grazie", "trovate le foto nella mail spedita da {v} ieri sera", "potete aggiungere {v} tra i destinatari per favore",
        "la conferma non è mai arrivata su {v} stranamente", "registratemi con {v} e non con quella dell'ufficio", "allego il modulo, per dubbi c'è {v} sempre attivo",
        "dal sito risulta {v} ma forse è sbagliata", "inviate il contratto a {v} così lo firmo", "mi iscrivo con {v} se va bene",
    ],
    "phone": [
        "se serve mi richiamate al {v} dopo pranzo", "il mio nuovo contatto è {v} da questa settimana", "mandate un messaggio a {v} quando siete sotto",
        "ho perso la chiamata, riprovate su {v} più tardi", "per urgenze risponde {v} anche la sera", "lascio il {v} alla reception come recapito",
        "il corriere può contattare {v} prima di passare", "segnate {v} al posto di quello vecchio", "in caso di ritardo avvisate {v} per cortesia",
        "mi trovate quasi sempre al {v} in mattinata", "il tecnico vi richiama da {v} nel pomeriggio", "aggiungete {v} al gruppo del corso",
    ],
    "tax_code": [
        "per la fattura uso {v} come intestazione", "il sistema rifiuta {v} non capisco perché", "ho già comunicato {v} allo sportello lunedì",
        "nella ricetta deve comparire {v} scritto bene", "vi lascio {v} per completare la pratica", "controllate che {v} coincida con la tessera",
        "l'anagrafica va aggiornata con {v} prima del rinnovo", "il modulo chiede {v} e la firma", "allo sportello risulta {v} associato alla pratica",
        "serve {v} per scaricare la certificazione", "inserisco {v} nel campo richiesto e invio", "la delega riporta {v} del delegante",
    ],
    "iban": [
        "il rimborso va accreditato su {v} entro il mese", "ho disposto il bonifico verso {v} stamattina", "le coordinate sono {v} come da contratto",
        "vi chiedo di stornare su {v} la differenza", "lo stipendio arriva su {v} da gennaio", "per la caparra usate {v} indicando la causale",
        "il conto è cambiato, ora è {v} a tutti gli effetti", "la banca segnala che {v} è stato chiuso", "addebitate le rate su {v} come concordato",
        "ricopio qui {v} per comodità vostra", "il fornitore chiede di pagare su {v} questa volta", "ho verificato {v} con la filiale",
    ],
    "card": [
        "il pagamento con {v} è stato rifiutato due volte", "ho prenotato usando {v} la settimana scorsa", "vi prego di bloccare {v} immediatamente",
        "l'addebito doppio è finito su {v} purtroppo", "registro {v} per gli acquisti ricorrenti", "la carta {v} scade tra poco",
        "potete rimborsare sulla stessa {v} usata al banco", "il terminale non legge {v} oggi", "ho sostituito {v} dopo lo smarrimento",
        "per la garanzia lascio {v} alla cassa", "risulta un movimento sospetto su {v} di stanotte", "uso ancora {v} per la mensa",
    ],
    "vat": [
        "la fattura va intestata alla posizione {v} per quest'anno", "ho verificato {v} nel registro online", "indicate {v} in calce al preventivo",
        "il portale non accetta {v} al primo tentativo", "nel contratto compare {v} come riferimento fiscale", "aggiornate l'archivio con {v} appena potete",
        "il commercialista chiede conferma di {v} entro venerdì", "l'ordine riporta {v} nella testata", "la nota di credito cita {v} in alto",
        "risulta attiva la posizione {v} dal mese scorso", "serve {v} per emettere il documento", "trascrivo {v} dal timbro",
    ],
}

# The announcing words of the row "after a label with a colon and no space".
LABELS = {
    "email": ["posta", "e-mail", "indirizzo"], "phone": ["recapito", "cellulare", "contatto"], "tax_code": ["codfiscale", "fiscale", "CodiceFiscale"],
    "iban": ["coordinate", "conto", "bonifico"], "card": ["cartadicredito", "numerocarta", "bancomat"], "vat": ["partitaiva", "PI", "iva"],
}

KEYS = {
    "email": ["posta_elettronica", "recapito_email", "mittente"], "phone": ["recapito", "cellulare", "numero_contatto"],
    "tax_code": ["codice_fiscale", "cfIntestatario", "fiscal_code"], "iban": ["coordinate_bancarie", "contoAccredito", "bank_account"],
    "card": ["numero_carta", "cartaPagamento", "payment_card"], "vat": ["partita_iva", "pivaCliente", "vat_number"],
}

# Lead words and the key of a second, escaped, member of a JSON document.
NOTES = ["richiesta \"urgente\" del cliente", "riga uno\nriga due", "città\taggiornata", "già verificato \\ archiviato", "però è così"]
NOTE_KEY = "osservazioni"

NEGATIVES = {
    "order_number": ["l'ordine {v} risulta spedito", "cerco la fattura {v} di marzo", "la pratica {v} è ancora aperta", "il collo {v} non è arrivato", "rif. {v} come da accordi", "lo scontrino {v} è illeggibile"],
    "date": ["la consegna è prevista il {v} salvo imprevisti", "ci vediamo il {v} in sede", "il contratto scade {v} e va rinnovato", "ho pagato il {v} in contanti"],
    "time": ["apriamo alle {v} tutti i giorni", "l'intervento dura {v} circa", "il turno è {v} questa settimana", "il video arriva a {v} e si blocca"],
    "amount": ["il totale è {v} iva compresa", "mi avete addebitato {v} per errore", "il budget arriva a {v} e non oltre", "restano da saldare {v} del lavoro"],
    "postcode": ["abito a {town} {v} vicino alla stazione", "spedite a {v} {town} per cortesia", "il CAP è {v} ({town}) come sempre", "zona {v} {town}, secondo piano"],
    "wrong_tax_code": ["ho scritto {v} ma il sistema lo rifiuta", "il codice {v} non è valido", "sul modulo c'è {v} con un errore", "provate con {v} se funziona"],
    "wrong_vat": ["la cifra {v} non risulta da nessuna parte", "ho trascritto {v} ma è errato", "la riga {v} del registro è sbagliata", "il portale scarta {v} ogni volta"],
    "wrong_card": ["la sequenza {v} viene respinta", "ho digitato {v} e dà errore", "il lettore segna {v} come non valido", "nel file c'è {v} da correggere"],
    "wrong_iban": ["la stringa {v} non passa il controllo", "mi avete mandato {v} che è errato", "il gestionale segnala {v} come irregolare", "copiato male: {v} non funziona"],
    "other_shapes": ["seguite {v} per gli aggiornamenti", "dopo l'aggiornamento alla {v} non parte", "l'errore è delle {v} nel registro", "il ticket {v} è stato chiuso"],
}

TOWNS = ["Ancona", "Lecce", "Mantova", "Novara", "Cosenza", "Ragusa", "Belluno", "Terni"]
