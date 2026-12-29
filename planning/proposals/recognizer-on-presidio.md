# Il recognizer su Presidio

**Stato: in corso. Passo 1 confermato, passo 2 proposto.** 2026-12-29.

*Documento di lavoro, scritto in italiano finché il disegno non è deciso. Alla fine viene tradotto in inglese, come il resto del repository.*

Questo documento ricostruisce, un passo alla volta, il disegno di come Pandokos trova i dati personali. Sostituirà la
[bozza sul confine del riconoscimento](recognition-boundary-high-level-design.md), che resta com'è finché i passi scritti qui non sono
confermati. Ogni passo viene confermato dal maintainer prima che si scriva il successivo.

## Perché si riparte

La bozza divideva il lavoro per **tipo di conoscenza**: ciò che è certo e internazionale in Pandokos, ciò che appartiene a una lingua o a
un paese nel recognizer. Il maintainer ha visto dove porta. La ricerca dei dati finiva in due posti: il telefono in Pandokos e il codice
fiscale nel recognizer, benché entrambi si trovino con una regola. E Pandokos stava per riscrivere, in Go, ciò che i riconoscitori di dati
personali fanno normalmente.

Lo schema consolidato divide per **funzione**. Un componente trova i dati, l'altro li sostituisce. Microsoft Presidio, lo strumento aperto
più noto del settore (licenza MIT), è costruito così: un *analyzer* che unisce un modello linguistico e pattern verificati, per lingua e per
paese, e un *anonymizer*. Il MVP di questo progetto lo usava. Fu lasciato quando si pensava a un recognizer dentro Pandokos, con fuori solo
un modello; ora che tutta la ricerca si sposta fuori, quel motivo non c'è più.

Presidio viene preso come **impalcatura**. Il modello è il nostro: quello scelto e misurato nella bozza. spaCy, che il MVP usava, non viene
usato: il maintainer ne ha trovato scarsi i risultati.

Cosa è stato provato ([script](../../experiments/pseudonymization/presidio/README.md)):

- il nostro modello gira dentro Presidio come un riconoscitore tra gli altri, senza caricare alcun modello spaCy, né torch, né transformers;
- le sole regole di Presidio trovano i telefoni in ogni scrittura, il codice fiscale e la partita IVA italiani, e-mail, IBAN e carta, in
  0,4 ms per testo e 131 MB;
- Presidio ha 86 riconoscitori di codici nazionali per 18 paesi, ciascuno marcato con il suo paese.

Cosa **non** è stato provato: la qualità delle sue regole sui nostri corpora, l'immagine del prodotto, e i 100 ms con tutto insieme.

## I passi

| # | Passo | Stato |
|---|---|---|
| 1 | Il confine: cosa fa Pandokos, cosa fa il recognizer | confermato il 2026-12-29 |
| 2 | Dentro il recognizer: Presidio, il nostro modello, e dove vanno le regole di una lingua | **proposto, qui sotto** |
| 3 | I tipi di dato: l'elenco aperto, i loro nomi internazionali, quali offre la 1.0 e con quale garanzia | |
| 4 | Lingua e paese: cosa significano e dove si indicano | |
| 5 | Un valore, un token: lo stesso valore scritto in due modi, i valori dichiarati, le parti di un nome | |
| 6 | Il contratto tra i due, e come cresce il sistema | |
| 7 | Chi arriva dalla v0.7, e il piano degli sprint | |

## Passo 1. Il confine

**Confermato il 2026-12-29.**

### La regola

> **Il recognizer trova. Pandokos sostituisce.**

- **Il recognizer** risponde a una domanda: *dove ci sono dati personali in questo testo, e di che tipo?* Ogni modo di trovarli è al suo
  interno: il modello linguistico, i pattern con le loro cifre di controllo, le regole di una lingua, i codici di un paese.
- **Pandokos** fa tutto il resto: decide cosa chiedere (la policy), dà a ogni valore il suo token, tiene l'archivio, ripristina le
  risposte, registra ciò che è avvenuto.

Nessun tipo di dato viene cercato in due posti.

### Cosa Pandokos sostituisce da solo

Senza chiedere a nessuno, Pandokos sostituisce **ciò che conosce già**. Conoscere un valore non è trovarlo: è cercare un testo esatto che
qualcuno ha dato.

| Cosa | Chi l'ha dato |
|---|---|
| I valori dichiarati: le persone di un ambito, con nomi, telefoni, indirizzi, codici | l'applicazione, con `register` |
| I valori già nell'archivio dell'ambito | una chiamata precedente, in cui sono stati trovati |
| Le espressioni e i termini del tenant | il tenant, nella sua policy |

Per cercare un valore noto Pandokos usa un solo confronto, uguale per ogni tipo: maiuscole e minuscole si equivalgono, spazi e
punteggiatura non contano. Non gli serve sapere che cos'è un telefono o un IBAN.

### Cosa richiede il recognizer

Tutto ciò che nessuno ha dichiarato.

**L'elenco dei tipi di dato è aperto, e lo decide il recognizer.** Pandokos non ha un elenco suo: chiede al recognizer quali tipi sa
trovare, e una policy può elencare quelli. La v0.7 ne conosce otto (nomi, indirizzi, e-mail, telefono, IBAN, carta, codice fiscale, partita
IVA), e non c'è motivo che restino otto: il modello scelto conosce 29 etichette, tra cui passaporto, patente, documento d'identità, data di
nascita, indirizzo IP, targa, nome utente, organizzazione; Presidio aggiunge i suoi riconoscitori. Il maintainer ha già fissato tre criteri, che il passo 3 svilupperà:

- **Il recognizer dichiara raggruppamenti, non le etichette del modello.** Dove il modello vede bene che c'è un dato ma ne sbaglia il nome
  (un codice fiscale chiamato "patente" o "conto"), le etichette si raggruppano in un tipo solo, il cui significato è quello di ciò che
  raggruppa. Il MVP lo faceva già per alcuni tipi.
- **Un elenco finito di tipi definiti e misurati.** Sono quelli di cui Pandokos dichiara le prestazioni.
- **Tutto il resto è offerto senza misura.** Chi scrive una policy può attivare un tipo non misurato, uno per uno, oppure chiedere "tutti i
  tipi", cioè ogni protezione che il recognizer sa dare. Lo fa in modo consapevole: la documentazione e la risposta dicono quali tipi sono
  misurati e quali no.

**Questo cambia ciò che era stato confermato nella bozza**, dove Pandokos da solo trovava e-mail, IBAN, carta e telefono. Il codice Go che
li trova viene cancellato, insieme alle liste e alle regole italiane che già dovevano uscire.

### Perché non si usa l'anonymizer di Presidio

Presidio ha due parti: l'*analyzer*, che trova, e l'*anonymizer*, che sostituisce. Qui si usa solo la prima. Il maintainer ha chiesto se
questo non sia rinunciare a un software solido, e ha indicato tre strade: far sostituire all'anonymizer; lasciare la logica in Pandokos e
farla chiamare dall'anonymizer; rinunciare all'anonymizer.

**Si rinuncia all'anonymizer, e non si perde nulla.** L'anonymizer fa una cosa sola: dato un testo e un elenco di posizioni, mette al
posto di ogni tratto il risultato di un'operazione (una parola fissa, una maschera, un hash, una cifratura, o una funzione scritta da chi
lo usa). Non ha memoria: non sa dare lo stesso token allo stesso valore in due chiamate, non ha un archivio, non ripristina i token in una
risposta. È ciò che Pandokos fa, ed è il cuore del prodotto:

| Serve a Pandokos | Lo fa l'anonymizer? |
|---|---|
| Lo stesso token per lo stesso valore, in tutte le chiamate di un ambito | no |
| L'archivio cifrato, per tenant, con scadenze e cancellazioni | no |
| Il ripristino dei token nella risposta, anche in streaming e negli argomenti dei tool | no |
| I valori noti, che non passano dal recognizer | no |
| Mettere un testo al posto di un tratto | sì |

Lo conferma il MVP: usava l'anonymizer solo passandogli una funzione propria, che parlava con il proprio archivio, e ripristinava i token
con codice proprio. Dell'anonymizer usava l'ultima riga della tabella.

Le altre due strade costano di più. Con la prima l'archivio, i token e i valori noti andrebbero spostati in Python, o divisi fra due
componenti. Con la seconda il recognizer richiamerebbe Pandokos mentre Pandokos aspetta la sua risposta: due componenti che dipendono
l'uno dall'altro.

È anche l'uso previsto: Presidio pubblica analyzer e anonymizer come due pacchetti separati, e documenta l'uso del solo analyzer. Ed è lo
schema dei sistemi a token: chi custodisce l'archivio dei token è un componente solo, e chi trova i dati è un servizio che non ha stato.
Così il recognizer resta **senza stato**: riceve un testo, risponde, non ricorda nulla. Si può fermare, duplicare e sostituire senza
toccare un dato.

### Il recognizer è opzionale, e lo è anche il suo modello

L'immagine del recognizer gira in due modi:

| | Trova | Memoria | Tempo per testo |
|---|---|---|---|
| **Solo regole** | i tipi che hanno un formato: e-mail, IBAN, carta, telefono, codici nazionali, indirizzi IP… | circa 130 MB | meno di 1 ms |
| **Regole e modello** | lo stesso, più i tipi che si capiscono solo dal contesto: nomi, indirizzi e gli altri del modello | circa 830 MB | circa 90 ms |

Un'installazione sceglie quindi fra tre:

| Installazione | Cosa è protetto |
|---|---|
| Nessun recognizer | ciò che Pandokos conosce: valori dichiarati, valori già visti, espressioni e termini del tenant |
| Recognizer, solo regole | lo stesso, più ogni valore che ha un formato |
| Recognizer con il modello | lo stesso, più ciò che si capisce solo dal contesto, come nomi e indirizzi |

La parte pesante è il modello, ed è il modello a diventare facoltativo. Chi oggi usa la v0.7 senza recognizer e protegge e-mail o telefoni
aggiunge quello piccolo.

### Nessuna protezione solo promessa

Questa regola della bozza resta. Una policy elenca i tipi di dato da cercare. Un tipo che l'installazione non sa trovare viene rifiutato
quando la policy viene scritta. Se il recognizer non risponde, le chiamate che ne hanno bisogno vengono rifiutate: niente esce in chiaro
perché mancava un componente.

### Cosa costa

- **Più cose dipendono dal recognizer.** Oggi una chiamata che protegge solo le e-mail non lo tocca. Dopo sì: un passaggio di rete in più, e
  un componente in più che deve essere attivo.
- **Chi usa la v0.7 senza recognizer deve installarne uno** per continuare a trovare e-mail, IBAN, carta e telefono.
- **spaCy resta installato come libreria**, perché Presidio lo richiede. Non carica modelli e non riconosce nulla.
- **Cadono tre capitoli della bozza**: il modulo da solo (3 e 4), i moduli dentro il recognizer (11), i telefoni in Pandokos (13.2). La
  scelta del modello e le sue misure (12) restano.

### Rimandato a un passo successivo

Una domanda riguarda il confine e qui non ha risposta: **quando due scritture sono lo stesso valore?** `+39 342 000 1234` e
`342 000 1234` sono lo stesso telefono, e può dirlo solo chi conosce i piani di numerazione. È il passo 5.

## Passo 2. Dentro il recognizer

**Proposto.** Il passo 1 dice che cosa fa il recognizer. Questo dice come è fatto dentro: che cosa si prende da Presidio, dove entra il
nostro modello, e dove vanno le regole di una lingua, che nella bozza erano i "moduli".

### Il percorso di un testo

```text
testo, lingua, paese, tipi richiesti
        │
        ▼
┌─ analyzer di Presidio ──────────────────────────────────────┐
│  sceglie i riconoscitori adatti a lingua, paese e tipi      │
│                                                             │
│  riconoscitori a regola          riconoscitore del modello  │
│  (di Presidio)                   (nostro)                   │
│  e-mail, IBAN, carta,            il modello, poi le regole  │
│  telefono, codici nazionali      della lingua               │
└──────────────────────────┬──────────────────────────────────┘
                           ▼
                 tutti i tratti trovati
                           │
                           ▼
                  la sintesi (nostra):
          un tratto solo dove due si sovrappongono,
          etichette raggruppate nei tipi di Pandokos
                           │
                           ▼
                    risposta definitiva
```

I pezzi sono tre, e solo il primo è di Presidio.

### Che cosa si prende da Presidio

| Si prende | A che serve |
|---|---|
| Il registro dei riconoscitori | sceglie quali far lavorare per una lingua, un paese e i tipi richiesti |
| I riconoscitori a regola internazionali | e-mail, IBAN, carta, telefono, indirizzo IP e simili, con le loro cifre di controllo |
| I riconoscitori nazionali | i codici di 18 paesi; per l'Italia codice fiscale, partita IVA, patente, passaporto, carta d'identità |
| La forma di un riconoscitore | la classe da cui deriva il nostro, e chiunque ne scriva uno nuovo |
| La traccia delle decisioni | per ogni tratto, quale riconoscitore l'ha trovato e perché: serve a capire un errore |

| Non si prende | Perché |
|---|---|
| I motori linguistici di spaCy e il suo riconoscitore | scartati dal maintainer; al loro posto il motore "vuoto" che Presidio prevede |
| L'anonymizer | passo 1 |
| Il server HTTP di Presidio | il contratto con Pandokos è nostro (passo 6) |

Le regole di Presidio non si prendono a scatola chiusa. Prima di adottarle si misurano sui nostri testi contro quelle della v0.7. Dove una
è peggiore, la si corregge con un riconoscitore nostro che la sostituisce, e la correzione si propone a Presidio.

### Il riconoscitore del modello

È il pezzo nostro: una classe che Presidio tratta come ogni altro riconoscitore. Dentro fa due cose in fila.

1. **Il modello legge il testo** e dà, per ogni parola, quanto è probabile che sia un nome, un indirizzo o un altro dei suoi tipi.
2. **Le regole della lingua** leggono quelle probabilità e decidono i tratti.

Senza regole per una lingua, il passo 2 è il più semplice possibile: si tiene ciò che supera una soglia. È il "modello da solo" delle
misure. Nel modo "solo regole" del passo 1 questo riconoscitore non c'è, e il modello non viene caricato.

### Dove vanno le regole di una lingua

**Dentro il riconoscitore del modello, come suo secondo passo.** Non sono riconoscitori a sé.

Il motivo è nel lavoro che fanno. Le regole italiane non trovano nomi per conto loro: **correggono la lettura del modello.** Tre esempi:

- il modello è incerto su "Rossi" in "il dott. Rossi": la regola vede il titolo e lo accetta;
- il modello segna "De" e "Luca" come due nomi: la regola li unisce in un cognome;
- il modello segna "Garibaldi 12" e lascia fuori "via": la regola completa l'indirizzo.

Per farlo devono vedere le probabilità del modello, parola per parola. In Presidio un riconoscitore non vede il lavoro di un altro: ognuno
legge il testo e i risultati si sommano. Quindi le regole devono stare dove sta il modello.

L'alternativa, cioè far girare il modello nel "motore linguistico" di Presidio e far leggere i suoi risultati a più riconoscitori, è la
strada pensata per spaCy: obbliga a usare le strutture dati di spaCy. Presidio stesso, per i modelli esterni, ha scelto la strada del
riconoscitore unico.

**Le regole di una lingua aggiungono e completano; non tolgono mai.** Ciò che il modello ha trovato sopra la soglia resta trovato. Lo
garantisce la costruzione: il risultato è l'unione di ciò che dà il modello da solo e di ciò che le regole aggiungono. E lo verifica un test
uguale per ogni lingua: su ogni testo dei corpora, ogni carattere coperto dal modello da solo è coperto anche con le regole. È il caso
dell'inglese che scrive in italiano e dà il suo indirizzo nella forma inglese: le regole italiane non lo capiscono, e non lo toccano.

Che cosa contengono le regole di una lingua resta ciò che si è misurato: le liste (nomi, cognomi, comuni, parole comuni), i titoli, le
particelle, le parole delle strade, e la soglia adatta a quella lingua. Per l'italiano valgono tre punti sui nomi e sette sugli indirizzi.

**La parola "modulo" non serve più.** Nella bozza indicava due cose diverse. Ora:

| Nella bozza | Qui |
|---|---|
| modulo di una lingua | le **regole della lingua**, dentro il riconoscitore del modello |
| modulo di un paese | i **riconoscitori nazionali** di Presidio, che esistono già |

### La sintesi

Presidio restituisce tutti i tratti di tutti i riconoscitori, anche quando si sovrappongono: `01234567897` può uscire come partita IVA e
come telefono. Il recognizer deve dare a Pandokos una risposta definitiva, quindi l'ultimo pezzo, nostro, sceglie:

- dove una regola con cifra di controllo e un altro riconoscitore segnano lo stesso tratto, **vince la regola verificata**;
- fra due tratti che si sovrappongono senza che uno sia verificato, vince **il più lungo**;
- le etichette vengono poi raggruppate nei tipi di Pandokos (passo 3).

È qui che modello e regole si completano: il modello vede che c'è un codice, la regola dice quale; dove nessuna regola lo dice, resta ciò
che ha visto il modello.

### Le parole che annunciano un dato

Alcune regole sono deboli da sole e diventano sicure se vicino c'è una parola: un numero di nove cifre è un passaporto se prima c'è scritto
"passaporto". Presidio lo fa, ma con le parole ridotte alla forma base da spaCy. Senza spaCy quella funzione non lavora.

Presidio permette di sostituirla con una propria. La proposta è una versione semplice, che confronta le parole così come sono scritte, senza
maiuscole. Quanto valga si vede misurando: per i codici con cifra di controllo, come codice fiscale e partita IVA, non serve.

### Che cosa entra nell'immagine

| Componente | Licenza | Nota |
|---|---|---|
| `presidio-analyzer` | MIT | |
| `phonenumbers` | Apache-2.0 | la versione Python di `libphonenumber`, usata da Presidio per i telefoni |
| spaCy, come libreria | MIT | richiesta da Presidio; nessun modello spaCy nell'immagine |
| il modello, il suo tokenizer, ONNX Runtime | Apache-2.0, MIT | come oggi; niente torch né transformers |

### Da verificare prima di chiudere il passo

Tre cose non sono ancora provate, e una di esse può cambiare la proposta:

1. **Le misure tengono.** Il riconoscitore del modello, scritto bene e fatto passare da Presidio, dà sulle cinque lingue gli stessi numeri
   della bozza.
2. **Le regole di Presidio sui nostri testi.** Quante parole innocue segnano nelle cinque lingue, e come vanno su codice fiscale, partita
   IVA, telefono, IBAN e carta rispetto alla v0.7.
3. **L'immagine.** Presidio e spaCy girano nell'immagine minima del prodotto, e tutto insieme resta nei 100 ms.
