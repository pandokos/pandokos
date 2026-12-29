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

**Proposto, riscritto il 2026-12-29.** La prima stesura è stata bocciata dal maintainer, a ragione: metteva in Presidio solo le regole,
faceva girare il modello con codice nostro e aggiungeva alla fine una "sintesi" nostra. Era reinventare ciò che esiste.

### Il principio

> **Il recognizer è Presidio, configurato. Il codice nostro è l'eccezione, e ogni eccezione va giustificata con una misura.**

### Tutto ciò che serve esiste già

Verificato sul codice di Presidio 2.2.366 e sulla pagina del modello.

| Serve | Esiste già | Dove |
|---|---|---|
| Far girare il modello dentro Presidio, senza spaCy | `HuggingFaceNerRecognizer`, con il motore linguistico "vuoto" | Presidio; si accende dalla configurazione |
| Lo stesso, scritto dagli autori del modello | `redact.presidio_recognizer(...)` | il repository del modello, che è dichiarato "per Presidio" |
| Testi lunghi, a finestre sovrapposte | il parametro del recognizer di Presidio; `stride` in quello degli autori | entrambi |
| Unire i pezzi di una parola | `aggregation_strategy` | entrambi |
| **Raggruppare le etichette del modello** | `label_mapping`: una tabella da etichetta del modello a tipo | Presidio; gli autori del modello ne pubblicano una |
| La soglia, anche per tipo | `threshold`, `score_thresholds` | Presidio |
| E-mail, IBAN, carta, telefono, IP, codici di 18 paesi | i riconoscitori predefiniti | Presidio |
| Scegliere i riconoscitori per lingua e per paese | il registro | Presidio |
| Parole da lasciare in chiaro, per richiesta | `allow_list` | Presidio |
| Quali tipi sa trovare, per lingua | `supportedentities` | Presidio |
| Togliere i doppioni dello stesso tipo | lo fa l'analyzer | Presidio |
| Scegliere fra tratti di tipo diverso che si sovrappongono | la regola che **Pandokos ha già** per unire ciò che trova | Pandokos v0.7 |

L'ultima riga toglie la "sintesi": il recognizer restituisce ciò che dà Presidio, e Pandokos applica la regola che ha.

La seconda strada indicata dal maintainer, `TransformersNlpEngine`, funziona ma richiede un modello spaCy per dividere il testo in parole.
`HuggingFaceNerRecognizer` è nato in Presidio proprio per evitarlo, quindi è quello che si propone.

### Che cosa resta da scrivere

| Che cosa | Quanto | Perché non esiste |
|---|---|---|
| Il file di configurazione di Presidio | un file YAML | è la configurazione |
| La tabella dei raggruppamenti | un pezzo di quel file | è la scelta del passo 3 |
| L'immagine | un Dockerfile | con dentro Presidio, il modello e la configurazione |

Codice Python nostro nel recognizer: **nessuno, nella proposta di partenza.**

### Tre domande aperte, da decidere con una misura

Il maintainer ha approvato l'impostazione del passo e ha risposto così alle tre domande.

**1. Le regole locali scritte da noi servono ancora?** *Va misurato e deciso caso per caso. In ogni caso va disegnato da subito come un
modulo locale si aggancia a Presidio:* il maintainer non è convinto che i moduli non servano più, e li vuole come pacchetti di
localizzazione rilasciati e mantenuti dall'organizzazione Pandokos, agganciati ai punti di estensione di Presidio.

Sul nuovo modello, in italiano:

| | Nomi | Indirizzi |
|---|---|---|
| Modello da solo | 91,0% | 91,5% |
| Modello con regole e liste italiane | 94,0% | 99,1% |
| v0.7 | 95,2% | 97,9% |

I punti di estensione di Presidio a cui un modulo si può agganciare sono quattro. Quale serve per quale regola lo dice la prova C.

| Punto di estensione | Che cosa permette | Esempio |
|---|---|---|
| Un riconoscitore a pattern, per lingua o per paese | trovare un dato dalla sua forma, con verifica e parole di contesto | un codice nazionale che Presidio non ha |
| Un riconoscitore a lista | segnare le parole di un elenco | i comuni di un paese |
| Il rinforzo dal contesto | vedere **tutti** i tratti trovati, con il loro punteggio, e alzarlo dove il contesto lo giustifica; la soglia si applica dopo | "dott." prima di un nome su cui il modello è incerto |
| Un riconoscitore derivato da quello del modello | cambiare, per una lingua, come si leggono i risultati del modello | unire "De" e "Luca" in un cognome |

Il terzo è il più promettente: è lo schema previsto da Presidio (i riconoscitori propongono con un punteggio, il contesto rinforza, la
soglia decide), e per costruzione **non toglie**: può solo alzare un punteggio.

**2. Con quale motore gira il modello?** *Va misurato, e si decide con i numeri.* Le misure della bozza sono fatte con ONNX e un modello
ridotto a 8 bit da noi (307 MB). La strada diretta di Presidio usa `transformers` e `torch` con il modello intero (1,2 GB). Gli autori
pubblicano una loro versione ONNX a 8 bit (641 MB).

**3. Serve un server nostro?** *Un servizio Presidio pulito è meglio. Si passa a un servizio nostro che avvolge Presidio solo se si
dimostra che è necessario.*

### Le prove

Sei prove. Ognuna risponde a una domanda, e il criterio per leggere il risultato è scritto prima di misurare. Nessuna tocca il codice
del prodotto: lavorano in `experiments/pseudonymization/presidio/`, su testi inventati.

| | Domanda | Chi la esegue |
|---|---|---|
| **A** | Presidio configurato, con il nostro modello e nessun codice nostro, dà i numeri della bozza? Con quale motore sta nei limiti? | Sonnet |
| **B** | Le regole di Presidio valgono quelle della v0.7? | Sonnet |
| **C** | Come si aggancia un modulo locale, e quanto rende? | Opus |
| **D** | Il servizio di Presidio così com'è basta a Pandokos? | Sonnet |
| **E** | spaCy era scarso per il suo modello, o per altro? | Sonnet |
| **F** | Un modello spaCy minimo, accanto al nostro, fa lavorare il contesto? | Sonnet |

**Prova A. Il modello dentro Presidio.**
Si configura Presidio con il motore "vuoto", `HuggingFaceNerRecognizer` e la tabella delle etichette, senza una riga di Python nostro. Si
misura sulle cinque lingue (nomi e indirizzi trovati, parole innocue segnate) e si confronta con la bozza: 93,0% e 87,8% in media. Poi
tempo e memoria con tre motori: `torch` e modello intero; ONNX a 8 bit degli autori; ONNX a 8 bit nostro.
*Criterio.* La qualità è confermata se è entro un punto dalla bozza; se no, si cerca la causa prima di andare avanti. Si sceglie il primo
motore, in quell'ordine, che sta nei 100 ms al 95° percentile e nei 1.000 MB senza perdere più di mezzo punto.

**Prova B. Le regole di Presidio.**
Su e-mail, IBAN, carta, telefono, codice fiscale e partita IVA si confrontano i riconoscitori di Presidio con il codice Go della v0.7,
sugli stessi testi: quanti ne trovano, e quante parole o numeri innocui segnano. Poi le parole innocue segnate nelle cinque lingue, con i
riconoscitori nazionali accesi tutti insieme e accesi per paese. Si controllano i due comportamenti protettivi che la v0.7 ha sul codice
fiscale.
*Criterio.* Un riconoscitore di Presidio si adotta com'è se trova non meno della v0.7 meno un punto e non segna più innocui. Dove non è
così, la prova dice quale e perché: è un candidato a una correzione nostra, da proporre anche a Presidio.

**Prova C. I moduli locali.**
È la prova di disegno, per questo va a Opus. Si prendono le regole italiane e, famiglia per famiglia (titoli, particelle, parole delle
strade, liste, soglie), si cerca il punto di estensione di Presidio più semplice che le realizza. Si costruisce un modulo italiano di
prova e si misura. Chi scrive il modulo lavora solo sulla metà dei testi fatta per scrivere regole; la misura si fa sull'altra metà.
Si controlla che il modulo non tolga mai nulla al modello, anche su testi di altre lingue.
*Risultato atteso.* Per ogni famiglia: quanto rende, quanto codice costa, a quale punto di estensione si aggancia. E come un modulo
diventa un pacchetto che si installa e si dichiara nella configurazione. La decisione su quali regole tenere resta al maintainer, caso
per caso.

**Prova D. Il servizio di Presidio.**
Si avvia il servizio HTTP di Presidio con la sola configurazione e si verifica, una per una, ciò che serve a Pandokos: caricare il modello
e un modulo locale dalla configurazione; scegliere per richiesta lingua, paese e tipi; elencare i tipi disponibili; dire la propria
versione, per ciò che Pandokos ricorda delle risposte; reggere una richiesta con molti testi, visto che ne accetta uno per chiamata.
*Criterio.* Il servizio pulito basta se ogni voce è coperta dalla configurazione. Per ogni voce scoperta la prova dice che cosa manca e
quanto piccolo sarebbe l'involucro nostro.

**Prova E. spaCy da solo.** *Aggiunta dal maintainer dopo i primi risultati.*
Nel MVP i risultati di spaCy erano scarsi. Era colpa del suo modello, o di limiti che avremmo con qualunque modello? Si fa girare
Presidio com'era nel MVP, con il modello spaCy grande della lingua, sugli stessi testi e con lo stesso conteggio della prova A.
*Criterio.* Se spaCy è sotto il nostro modello di più di tre punti, la causa era il modello e la scelta è confermata. Se è vicino, va
capito perché prima di andare avanti.

**Prova F. Un pacchetto spaCy minimo, per il contesto.** *Aggiunta dal maintainer.*
La prova D ha mostrato che senza un motore linguistico le parole di contesto non hanno effetto. È la seconda strada indicata dal
maintainer: `TransformersNlpEngine`, cioè un modello spaCy piccolo che divide il testo in parole e le riduce alla forma base, e il nostro
modello per il riconoscimento. Si misura che cosa si guadagna (le regole deboli rinforzate dal contesto, e i nomi incerti) e che cosa
costa: tempo, memoria, un modello spaCy per ogni lingua, e le lingue per cui spaCy non ne ha uno.
*Criterio.* Si adotta se il guadagno è misurabile e il costo sta nei limiti. Il risultato serve alla prova C, che decide dove si
agganciano i moduli locali.

**Ordine.** B e D partono insieme: non usano il modello, o lo usano poco. A gira da sola, perché misura i tempi e la macchina è condivisa.
E e F vengono dopo A. C viene per ultima, perché parte dalla configurazione di A e dal risultato di F. Le parti di un nome e le parole note non si provano qui: sono il passo 5.

### Che cosa cade della bozza

- I "moduli" come erano pensati nella bozza. Quelli di paese sono i riconoscitori nazionali di Presidio; quelli di lingua diventano
  pacchetti agganciati ai punti di estensione di Presidio (domanda 1).
- Il riconoscitore del modello scritto da noi, e la "sintesi".
- Il contratto versione 2 con risposte definitive: si ridiscute al passo 6, partendo dal servizio di Presidio.
