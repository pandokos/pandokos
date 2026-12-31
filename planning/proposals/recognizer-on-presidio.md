# Il recognizer su Presidio

**Stato: accettato. I sette passi sono confermati dal maintainer.** 2026-12-31. Due passi sono stati corretti da passi successivi, e il testo lo dice dove accade: il passo 2 dal passo 6 (il server e il contratto restano i nostri) e dal passo 7 (**il recognizer non usa Presidio**: ne tiene la divisione dei compiti e le forme, non il pacchetto).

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
- Presidio ha 83 riconoscitori di codici nazionali per 18 paesi, ciascuno marcato con il suo paese.

Cosa **non** è stato provato: la qualità delle sue regole sui nostri corpora, l'immagine del prodotto, e i 100 ms con tutto insieme.

## I passi

| # | Passo | Stato |
|---|---|---|
| 1 | Il confine: cosa fa Pandokos, cosa fa il recognizer | confermato il 2026-12-29 |
| 2 | Dentro il recognizer: Presidio, il nostro modello, e dove vanno le regole di una lingua | confermato "per ora" il 2026-12-29; corretto dai passi 6 e 7 |
| 3 | I tipi di dato: l'elenco aperto, i loro nomi internazionali, quali offre la 1.0 e con quale garanzia | confermato il 2026-12-30 |
| 4 | Lingua e paese: cosa significano e dove si indicano | confermato il 2026-12-30 |
| 5 | Un valore, un token: lo stesso valore scritto in due modi, i valori dichiarati, le parti di un nome | chiuso il 2026-12-31 |
| 6 | Il contratto tra i due, e come cresce il sistema | approvato e chiuso il 2026-12-31 |
| 7 | Chi arriva dalla v0.7, il motore, e il piano degli sprint | confermato il 2026-12-31 |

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

**Confermato "per ora" dal maintainer il 2026-12-29, poi corretto: dal passo 6 (il server e il contratto restano i nostri) e dal passo 7 (senza Presidio). Il testo sotto è quello confermato allora.** La prima stesura è stata bocciata dal maintainer, a ragione: metteva in Presidio solo le regole,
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

Codice Python nostro nel recognizer: **nessuno, nella proposta di partenza.** *Le prove hanno smentito questo punto: vedi "L'esito delle prove".*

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

*Le prove F e C hanno smentito la frase che segue: il rinforzo dal contesto non porta nulla.* Il terzo è il più promettente: è lo schema previsto da Presidio (i riconoscitori propongono con un punteggio, il contesto rinforza, la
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

### L'esito delle prove

Le sei prove sono state eseguite. I dettagli e i comandi sono nelle cartelle `experiments/pseudonymization/presidio/a` … `f`.

| Prova | Esito in una riga |
|---|---|
| **A** | Il riconoscitore standard di Presidio legge il modello peggio di noi: nomi da 93,0% a 86,7%, indirizzi da 87,8% a 76,9% (media di cinque lingue). In più richiede `torch`, e la memoria va da 1.190 a 1.570 MB secondo il motore. |
| **B** | Sui nostri testi le regole di Presidio sono peggiori di quelle della v0.7 per cinque kind su sei (carta 61,6% contro 99,5%; IBAN 88,7% contro 100%; codice fiscale e partita IVA 83% contro 100%; telefono 95,8% contro 100%, con più date prese per telefoni). I testi favoriscono la v0.7, le cui regole sono state corrette su estrazioni precedenti degli stessi. |
| **C** | Un modulo locale è una cartella di dati. Rende una sola famiglia di regole in modo netto (la forma dell'indirizzo: da 91,5% a 99,4%) e una in modo stretto (le liste di nomi: da 91,0% a 93,2%). Un modulo che può solo aggiungere non toglie mai nulla, in nessuna lingua. |
| **D** | Il servizio di Presidio si può usare senza modificarlo, ma non basta la configurazione: servono un'immagine nostra e circa 40 righe di Python. |
| **E** | Presidio con i modelli grandi di spaCy trova il 72,8% dei nomi e il 7,5% degli indirizzi interi. La causa delle prestazioni scarse era il modello. |
| **F** | Un modello spaCy piccolo fa funzionare le parole di contesto, ma non cambia nessuno dei valori trovati dal modello, e sulle regole guadagna pochi punti introducendo errori nuovi. |

**Perché Presidio legge il modello peggio.** Per ogni parola il modello dà una probabilità a ciascuna delle sue etichette e a "niente".
Noi sommiamo le probabilità delle etichette dello stesso kind; Presidio, come il codice degli autori, tiene solo l'etichetta più
probabile. Su 335 valori persi, 327 hanno una parola in cui "niente" vince di poco. Nessuna soglia e nessuna strategia di
aggregazione configurabile li recupera.

**Perché il contesto non serve.** Il riconoscitore del modello non ha parole di contesto, quindi non partecipa. Sulle regole il
confronto è per pezzi di parola ("cancellato" contiene "cell"), guarda solo le cinque parole prima del valore, non riconosce
espressioni di due parole, e le liste sono quasi tutte in inglese. Richiede inoltre un modello spaCy per lingua, che esiste per 22
lingue.

**Come un modulo non toglie mai.** In Presidio un riconoscitore non vede ciò che hanno trovato gli altri: può solo aggiungere. Il
crollo misurato nella bozza (indirizzi inglesi da 97% a 6,1%) veniva da due regole italiane che **rileggevano** ciò che aveva trovato
il modello. Un modulo fatto solo di riconoscitori propri non può farlo, per costruzione.

### Chiusura del passo 2

*Confermata "per ora" dal maintainer il 2026-12-30, con la riserva scritta in "L'alternativa senza Presidio".*

Il principio resta: **il recognizer è Presidio, configurato; il codice nostro è l'eccezione, e ogni eccezione è giustificata da una
misura.** Le misure giustificano queste eccezioni, tutte in un solo pacchetto Python nostro, installato nell'immagine e dichiarato
nella configurazione di Presidio:

| Eccezione | Quanto | La misura che la giustifica |
|---|---|---|
| Il riconoscitore del modello: una classe registrata in Presidio, che legge il modello sommando le probabilità e gira su ONNX senza `torch` | circa 30 righe | prova A: 6 punti sui nomi, 11 sugli indirizzi, e circa 400 MB |
| Il riconoscitore a lista: una classe generica, i dati stanno nel modulo | circa 40 righe | prova C: la lista come configurazione costa 63 ms e 262 MB; la classe 0,2 ms e 18 MB |
| I pattern della v0.7 passati alle classi standard di Presidio, che tengono la loro verifica (cifra di controllo) | una riga per kind | prova B: i pattern di Presidio sono peggiori per cinque kind su sei. Verificato su quattro testi che le classi li accettano; la misura intera è la prima prova del passo 3. La configurazione YAML non lo permette: Presidio rifiuta i pattern su un riconoscitore standard |
| L'avvio del servizio: versione, limite sulla dimensione della richiesta, errore esplicito se il modello non risponde | circa 40 righe | prova D: il servizio standard risponde "nessun dato trovato" quando il modello fallisce |

In tutto circa 110 righe di Python. Il resto è di Presidio: il servizio, il registro dei riconoscitori, la configurazione, la scelta
per lingua, la libreria dei telefoni, i riconoscitori nazionali con le loro verifiche.

**Che cosa non si costruisce:** spaCy, il rinforzo dal contesto, un server nostro, un pacchetto per ogni modulo, un registro di
plugin.

**Un modulo locale** è una cartella di dati dentro quel pacchetto: un pezzo di configurazione (pattern) e le sue liste. Una seconda
lingua non richiede Python. Un modulo contiene solo riconoscitori propri: non rilegge e non corregge ciò che trova il modello.

**Che cosa il passo 2 lascia aperto, e a quale passo:**

- **Le regole per i dati dalla forma fissa** (passo 3). La prova B dice che quelle di Presidio, così come sono, non valgono quelle
  della v0.7 sui nostri testi. Il confine del passo 1 non cambia: queste regole stanno nel recognizer. Ma un kind entra nell'elenco
  dei "misurati" solo se supera la misura, e dove la regola di Presidio non basta va sostituita con una nostra nello stesso punto di
  aggancio. Va misurata anche l'unione di regole e modello, che da solo segna già telefoni e codici fiscali.
- **Come lingua e paese scelgono i riconoscitori** (passo 4). La prova C propone di far viaggiare la coppia nel campo `language` di
  Presidio (per esempio `en-IT`). Funziona, ma ogni riconoscitore deve elencare tutte le coppie che serve, e una coppia non elencata
  dà errore: va valutato contro alternative.
- **Le sovrapposizioni fra tratti** (passi 5 e 6). Presidio restituisce tratti sovrapposti di tipo diverso; li risolve Pandokos. La
  prova C indica tre correzioni alla regola che Pandokos ha già.
- **I tempi.** Sulla macchina delle prove il modello da solo ha dato 127 ms mediani, contro gli 87 di una misura precedente: la
  macchina non è stabile, e il limite va verificato sul server di riferimento.

### L'alternativa senza Presidio

Il maintainer ha chiesto di portare avanti, con le stesse prove, anche l'ipotesi di un recognizer **senza Presidio**, e di decidere
alla fine se valga la pena portarselo dietro. Il dubbio è fondato: delle cose che fanno la qualità, il riconoscitore del modello e i
pattern sono nostri in entrambe le soluzioni.

Le due soluzioni hanno lo stesso confine (passo 1) e lo stesso modello, letto allo stesso modo. Cambia che cosa sta intorno.

| | Con Presidio | Senza Presidio |
|---|---|---|
| Servizio HTTP, registro, configurazione, scelta per lingua | di Presidio | da scrivere e mantenere |
| Verifiche dei dati a forma fissa, libreria dei telefoni, 83 riconoscitori nazionali | di Presidio | da scrivere, o da rinunciarvi |
| Riconoscitore del modello, pattern, liste | nostri | nostri |
| Memoria, tempo, dimensione dell'immagine | da misurare | da misurare |
| Dipendenze e loro stranezze (chiavi scartate in silenzio, errore su una lingua non elencata) | da gestire | nessuna |

Ogni prova dei passi successivi misura entrambe. La decisione si prende al passo 7, con questa tabella riempita di numeri: righe di
codice nostro, qualità per kind, memoria, tempo.

**Una riserva sulle misure.** Tutti i testi usati finora sono stati generati in questo progetto, e le regole della v0.7 sono state
corrette su estrazioni degli stessi testi. Che un prodotto nato per questo compito risulti peggiore può dipendere in parte da questo.
Una misura su testi non nostri è l'unico modo di saperlo.

### Che cosa cade della bozza

- I "moduli" come erano pensati nella bozza. Quelli di paese sono i riconoscitori nazionali di Presidio; quelli di lingua diventano
  pacchetti agganciati ai punti di estensione di Presidio (domanda 1).
- La "sintesi" fuori da Presidio. Il riconoscitore del modello scritto da noi invece resta, come classe registrata in Presidio (vedi la proposta di chiusura).
- Il contratto versione 2 con risposte definitive: si ridiscute al passo 6, partendo dal servizio di Presidio.

---

## Passo 3. I kind

*Confermato dal maintainer il 2026-12-30, con le decisioni e le misure riportate sotto.*

### La regola

**Un kind è un significato, non una fonte.** "Telefono" è un kind; che lo trovi una regola, il modello o entrambi è un dettaglio del
recognizer, che chi scrive una policy non vede. Il recognizer dichiara, per ogni kind, da quali fonti lo ricava e se è misurato.

Segue dai tre criteri fissati dal maintainer al passo 1: il recognizer dichiara i raggruppamenti; i kind definiti e misurati sono
un elenco finito; tutto il resto è non misurato e si sceglie uno per uno, o con "tutti i kind", a rischio di chi sceglie.

### La prima misura: i dati a forma fissa (prova G)

La prova G ha confrontato, sui testi della prova B, tre modi di trovare e-mail, IBAN, carta, telefono, codice fiscale e partita IVA.
I dettagli sono in `experiments/pseudonymization/presidio/g`.

| Valori trovati, % | Presidio com'è | Presidio con le forme della v0.7 | Senza Presidio (v0.7) |
|---|---|---|---|
| E-mail, testi strutturati | 100 | 100 | 100 |
| E-mail, conversazioni | 74,0 | 74,0 | 100 |
| IBAN | 88,7 | 100 | 100 |
| Carta | 61,6 | 100 | 99,5 |
| Telefono | 95,8 | 95,8 | 100 |
| Codice fiscale | 0 | 100 | 100 |
| Partita IVA | 83,0 | 100 | 100 |
| IBAN con la cifra di controllo sbagliata | 0 | 0,6 | 100 |
| Carta e partita IVA con la cifra di controllo sbagliata | 0 | 0 | 0 |
| Dati innocui presi per personali, su 2.400 righe | 122 | 123 | 67 |
| Righe di codice nostro | 0 | 45 | 626 |

Quattro fatti da questa prova.

- **Con le forme della v0.7, le classi di Presidio raggiungono la v0.7 sui valori validi.** Restano indietro su due punti: il
  telefono (95,8%) e le e-mail con un dominio che non esiste su Internet, come `.example` o `.local`, che Presidio scarta di
  proposito.
- **La v0.7 non usa quasi espressioni regolari: giudica le forme con codice.** Le espressioni passate a Presidio sono quindi una
  traduzione fatta per la prova, non una copia. I controlli che guardano intorno al valore (è una data? un importo? c'è una parola
  che annuncia un telefono?) nelle classi di Presidio non si possono fare: per questo marca più dati innocui.
- **Il telefono di Presidio ha un'impostazione standard che toglie date e orari** senza perdere telefoni (da 118 a 82 dati innocui).
- **Il modello ha già etichette sue per questi kind, e oggi non le leggiamo.** Leggendole, chiude quasi tutto ciò che le regole
  lasciano: telefoni al 100%, e-mail nelle conversazioni al 99,6%, valori con la cifra di controllo sbagliata fra il 97 e il 100%.
  Il prezzo è nei testi fatti di soli numeri e codici, dove le parole innocue marcate salgono da 7 a 15 su 100. Da solo è debole
  sul codice fiscale (fra 46 e 71%).

### Che cosa ne segue

**Regola e modello insieme, per ogni kind a forma fissa.** La regola trova ciò che si può verificare, con la sua cifra di controllo.
Il modello trova ciò che ne ha l'aspetto ma la regola non può garantire: un valore battuto male, una scrittura non prevista. È la
stessa divisione dei compiti di nomi e indirizzi, e toglie il bisogno di allentare le verifiche delle regole.

**Con questo, le due soluzioni si equivalgono in qualità sui dati a forma fissa.** La differenza che resta è il costo: 45 righe e le
verifiche di Presidio, contro 626 righe nostre che fanno anche i controlli sul contesto e marcano circa la metà dei dati innocui.

### I tre livelli

| Livello | Che cosa contiene | Che cosa promette |
|---|---|---|
| **Misurati** | un elenco finito di kind, ciascuno con i numeri pubblicati e con le lingue e i paesi su cui è stato misurato | i numeri pubblicati |
| **Dichiarati** | gli altri raggruppamenti di etichette del modello, e i riconoscitori nazionali di Presidio non misurati | che il recognizer li cerca; nessun numero |
| **Tutti i kind** | misurati e dichiarati insieme, compresi quelli aggiunti da una versione futura | niente oltre i due sopra |

"Misurato" vale per una coppia: il kind e la lingua o il paese. Il codice fiscale è misurato per l'Italia; per un altro paese è
dichiarato finché qualcuno non lo misura. Un kind entra fra i misurati con una soglia fissata prima della misura, uguale per tutti.

### I raggruppamenti

*Tabella riallineata alle decisioni prese dopo le misure: `place` è misurato, `birth_date` è entrato in `date`, c'è `id_code`, e le regole che venivano da Presidio sono forme nostre (passo 7).*

Il modello ha 29 etichette. Sulle etichette dei codici si confonde: segna tutti i codici fiscali, ma mai con l'etichetta giusta.
Vanno quindi raggruppate per significato, e dove una regola riconosce il kind preciso vale la regola.

| Kind | Regola | Etichette del modello | Livello proposto |
|---|---|---|---|
| `person` | liste del modulo locale | PERSON | misurato |
| `address` | forma dell'indirizzo del modulo locale | STREET_ADDRESS, POSTCODE, e LOCATION quando è attaccata a una di queste | misurato |
| `place` | no | LOCATION da sola | misurato |
| `email` | sì | EMAIL | misurato |
| `phone` | sì | PHONE | misurato |
| `card` | sì | CREDIT_CARD, CREDIT_CARD_CVV | misurato |
| `bank_account` | IBAN | BANK_ACCOUNT | misurato |
| `tax_code` | per paese | TAX_ID | misurato per paese |
| `vat` | per paese | nessuna propria | misurato per paese |
| `identity_document` | per paese | NATIONAL_ID, PASSPORT, DRIVER_LICENSE, MEDICAL_ID, LICENSE_NUMBER | dichiarato |
| `id_code` | no: è il kind generico dei codici, che comprende i tre sopra e ciò che solo il modello segna come codice | tutte le etichette dei tre kind sopra | misurato insieme a `tax_code` e `vat` |
| `date` | forme numeriche | DATE, DATE_OF_BIRTH, AGE | dichiarato |
| `organization` | no | ORGANIZATION | dichiarato |
| `account` | no | USERNAME, ACCOUNT_ID | dichiarato |
| `secret` | no | PASSWORD, SECRET | dichiarato |
| `network_address` | sì, per IP e MAC | IP_ADDRESS, MAC_ADDRESS, DEVICE_ID | dichiarato |
| `url` | sì | URL | dichiarato |
| `coordinates` | no | COORDINATE | dichiarato |
| `vehicle` | per paese, dove c'è una forma | VEHICLE_ID | dichiarato |

**Un indirizzo è un solo tag.** Le parole segnate come indirizzo che si toccano, separate solo da spazi e punteggiatura, formano
un solo tratto e ricevono un solo tag: "via Roma 3, 20100 Milano" è un `address`. Una città nominata da sola, lontano da una via,
non è un indirizzo: è un `place`, che una policy può scegliere di non coprire. La misura fatta finora conta così: richiede
l'indirizzo intero e non conta né a favore né contro le città isolate.

**L'etichetta scritta nel tag**, per kind e per lingua. Le regole della v0.7 restano: solo lettere maiuscole senza accenti, da 2 a
16, e una stessa parola può valere in più lingue solo se indica lo stesso kind. La v0.7 ha le colonne inglese e italiana per i primi
kind; il resto è proposto.

| Kind | en | it | fr | de | es |
|---|---|---|---|---|---|
| `person` | PERSON | PERSONA | PERSONNE | PERSON | PERSONA |
| nome di battesimo | NAME | NOME | PRENOM | VORNAME | NOMBRE |
| cognome | SURNAME | COGNOME | NOM | NACHNAME | APELLIDO |
| `address` | ADDRESS | INDIRIZZO | ADRESSE | ADRESSE | DIRECCION |
| `place` | PLACE | LUOGO | LIEU | ORT | LUGAR |
| `email` | EMAIL | EMAIL | EMAIL | EMAIL | EMAIL |
| `phone` | PHONE | TELEFONO | TELEPHONE | TELEFON | TELEFONO |
| `card` | CARD | CARTA | CARTE | KARTE | TARJETA |
| `bank_account` | BANKACCOUNT | CONTO | COMPTE | KONTO | CUENTA |
| `tax_code` | TAXCODE | CODICEFISCALE | NUMEROFISCAL | STEUERNUMMER | NUMEROFISCAL |
| `vat` | VAT | PARTITAIVA | TVA | USTID | IVA |
| `identity_document` | DOCUMENT | DOCUMENTO | DOCUMENT | AUSWEIS | DOCUMENTO |
| `id_code` | IDCODE | CODICE | CODE | KENNZAHL | CODIGO |
| `date` | DATE | DATA | DATE | DATUM | FECHA |
| `organization` | ORGANIZATION | ORGANIZZAZIONE | ORGANISATION | ORGANISATION | ORGANIZACION |
| `account` | ACCOUNT | UTENZA | IDENTIFIANT | KENNUNG | USUARIO |
| `secret` | SECRET | SEGRETO | SECRET | GEHEIMNIS | SECRETO |
| `network_address` | NETADDRESS | INDIRIZZORETE | ADRESSERESEAU | NETZADRESSE | DIRECCIONRED |
| `url` | URL | URL | URL | URL | URL |
| `coordinates` | COORDINATES | COORDINATE | COORDONNEES | KOORDINATEN | COORDENADAS |
| `vehicle` | VEHICLE | VEICOLO | VEHICULE | FAHRZEUG | VEHICULO |

Le etichette in francese, tedesco e spagnolo vanno riviste da chi parla la lingua. Il tedesco `NAME` è evitato di proposito:
in tedesco indica anche il cognome.

### Che cosa è misurato oggi, e in quali lingue

| Kind | Dove è misurato oggi | Che cosa manca |
|---|---|---|
| `person`, `address` | italiano, inglese, francese, tedesco, spagnolo | niente per le cinque lingue |
| `email`, `card`, `bank_account` | solo testi italiani | testi nelle altre quattro lingue; IBAN degli altri paesi |
| `phone` | solo numeri italiani | numeri degli altri paesi |
| `tax_code`, `vat` | solo Italia | gli altri paesi. Presidio ha riconoscitori nazionali per Germania, Spagna, Regno Unito e Stati Uniti; **per la Francia non ne ha nessuno** |

Le lingue dichiarate sono cinque. I paesi vanno decisi: un kind a sintassi nazionale si può dire misurato solo paese per paese.

Questa tabella è un'ipotesi. Prima di confermarla serve una misura che non abbiamo: **quante volte il modello scambia un'etichetta
per un'altra**, etichetta per etichetta. È quella che dice quali gruppi sono giusti.

### Decisioni del maintainer sul passo 3 (2026-12-30)

- Il kind `iban` della v0.7 diventa `bank_account`. Chi aggiorna dalla v0.7 riscrive la policy: il prodotto non è diffuso, e non si
  costruisce una conversione.
- Si misurano **tutti i kind** in **cinque lingue** (italiano, inglese, francese, tedesco, spagnolo) e **sei paesi** (Italia, Francia,
  Germania, Spagna, Regno Unito, Stati Uniti). Per l'inglese si misurano entrambi i paesi.
- I riconoscitori per la Francia li scriviamo noi, partendo da ciò che la comunità ha già.

- **Esiste un kind generico `id_code`** ("codice identificativo"), per i codici di una persona che il modello trova ma non sa
  nominare: il modello non distingue codice fiscale, partita IVA e documento d'identità (misura in `kinds/m3`). `tax_code` e `vat`
  li nomina solo una regola. Etichette proposte: `IDCODE`, `CODICE`, `CODE`, `KENNZAHL`, `CODIGO`.
- **`birth_date` confluisce in `date`**: il modello non distingue una data di nascita dalle altre.

### Da dove si parte per la Francia, e per i codici nazionali in genere

L'ultima versione pubblicata di Presidio (2.2.366, quella delle prove) non ha riconoscitori francesi. Esiste però una libreria
matura che **verifica** i codici nazionali di una novantina di paesi, `python-stdnum`: per la Francia ha il numero fiscale (`nif`),
la partita IVA (`tva`), il numero di previdenza (`nir`), `siren` e `siret`; per gli altri cinque paesi ha i codici fiscali e le
partite IVA. Verifica un valore candidato, non lo cerca nel testo: a un riconoscitore manca solo la forma da cercare. Serve a
entrambe le soluzioni, con e senza Presidio.

Due cose da verificare prima di adottarla: la licenza (LGPL 2.1 o successiva, diversa da quelle già nell'immagine) e se la comunità
di Presidio ha già riconoscitori francesi fuori dal pacchetto ufficiale.

### Il piano delle misure

*Da confermare prima dell'avvio.*

| | Che cosa | Chi |
|---|---|---|
| **1. I testi** | Testi inventati per ogni lingua e paese, con valori di tutti i kind e righe innocue (date, importi, numeri d'ordine), divisi in una metà per scegliere e una per misurare. I valori a forma fissa li produce una libreria esistente di dati finti, non codice nostro. Chi genera i testi non scrive regole. | Sonnet |
| **2. I riconoscitori francesi** | Ricerca di ciò che esiste; poi forma da cercare più verifica della libreria, per numero fiscale, partita IVA e numero di previdenza. Scritti solo sulla metà per scegliere. | Sonnet |
| **3. Gli scambi fra etichette** | Per ogni etichetta del modello e per ogni lingua: quante volte segna il valore, e con quale etichetta. Decide i raggruppamenti. | Sonnet |
| **4. Tutti i kind, due soluzioni** | Per ogni kind, lingua e paese: valori trovati interi e parole innocue marcate, con Presidio e senza. Stesso modello, stessa lettura. Si verifica anche che un indirizzo esca come un solo tratto. | Sonnet |
| **5. Testi non nostri** | Le stesse due soluzioni su una raccolta pubblica, per sapere quanto i numeri dipendono dai nostri testi. | Sonnet |

La prima viene prima di tutte. La 2, la 3 e la 5 possono andare insieme; la 4 per ultima.

**La soglia per dirsi "misurato", fissata prima di misurare:** almeno 90 valori interi trovati su 100 in ogni lingua e paese
dichiarati, e non più di 3 parole innocue marcate su 100. Un kind che non la supera resta "dichiarato", con i suoi numeri pubblicati.

### Domande aperte del passo 3

1. **La soglia proposta qui sopra.**
2. **La licenza di `python-stdnum`.**

### L'esito delle misure del passo 3

Le misure sono in `experiments/pseudonymization/kinds` (testi, `m2`, `m3`, `m4`) e `experiments/pseudonymization/public`. I numeri
che seguono vengono dalla metà dei testi tenuta per misurare; soglie e scelte sono state fissate prima, sull'altra metà.

**Le due soluzioni sono alla pari in qualità.** Regole e modello insieme, tutti i kind, sei coppie lingua-paese:

| | Valore trovato con il kind giusto | Valore coperto da un tag qualunque | Parole innocue marcate, tutti i kind insieme | Righe di Python nostre |
|---|---|---|---|---|
| Con Presidio e la tabella dei codici nazionali | 87,2% | 94,6% | 7,3 su 100 | 279 |
| Con Presidio e i suoi riconoscitori nazionali | 86,2% | 94,4% | 7,3 su 100 | |
| Senza Presidio | 85,9% | 93,2% | 7,1 su 100 | 819 |
| Solo il modello | 85,0% | 92,8% | 7,1 su 100 | |

Tempo e memoria: 45 ms mediani e 806 MB con Presidio, 40 ms e 738 MB senza. La differenza di tempo è dentro il rumore.

**Quali kind superano la soglia in tutte le coppie** (90 valori su 100 e non più di 3 parole innocue su 100, regole e modello insieme):

| Kind | Con Presidio | Senza Presidio | Chi lo porta |
|---|---|---|---|
| `person`, `place`, `email`, `card` | sì | sì | il modello (per e-mail anche la regola) |
| `phone` | sì | sì | regola e modello, servono entrambi |
| `tax_code`, `vat` | sì, contando anche `id_code` | sì, contando anche `id_code` | regola e modello, servono entrambi |
| `url` | sì | no (4 coppie su 6) | la regola di Presidio |
| `network_address` | 5 su 6 | 2 su 6 | il modello |
| `bank_account` | 4 su 6 | 4 su 6 | il modello; cade su Regno Unito e Stati Uniti, dove non c'è l'IBAN |
| `identity_document` | 3 su 6 | 3 su 6 | il modello |
| `secret` | 2 su 6 | 2 su 6 | il modello |
| `address` | 1 su 6 | 1 su 6 | il modello |
| `vehicle`, `coordinates`, `account`, `date`, `organization` | 0 o 1 su 6 | 0 su 6 | il modello |

Cinque fatti da questa misura.

- **L'indirizzo non supera la soglia.** Esce come un solo tag nel 77,7% dei casi (63% in italiano e spagnolo, 71% in francese, 92% nel
  Regno Unito). Non è mai perso del tutto: è tagliato, o diviso in più tag. La soglia del modello per l'indirizzo è stata alzata per
  non marcare misure e quantità; sulla metà per scegliere, una soglia più bassa dava 88,5% con 3 parole innocue su 100.
- **La maggior parte dei fallimenti è un tag sbagliato, non un dato lasciato in chiaro.** Coperti da un tag qualunque: utenza 99,9%,
  conto bancario 99,5%, documento 99,2%, segreto 97,9%. I dati davvero persi sono date (74,9%), coordinate (77,7%),
  organizzazioni (83,7%) e indirizzi (84,7%).
- **Tutti i kind insieme marcano 7,3 parole innocue su 100**: circa 5 nelle conversazioni e 22,7 nei testi strutturati. Il limite di 3
  vale per kind, e nessun kind da solo lo supera.
- **I riconoscitori nazionali di Presidio non bastano**, tranne la partita IVA tedesca. La tabella dei codici nazionali serve a
  entrambe le soluzioni.
- **La lettura "una soglia per kind" resta.** L'alternativa con una soglia sola e il kind più probabile è peggiore quasi ovunque.

**Sui testi pubblici non nostri** il modello non risulta favorito dai nostri testi: nomi e indirizzi al 98,4% su documenti finanziari
sintetici, nomi all'88,2% su frasi di enciclopedia scritte da persone. Lì lascia in chiaro soprattutto i nomi di persone famose. Le
regole della v0.7 invece erano favorite fuori dall'Italia: telefoni al 51% in inglese e all'81% in spagnolo. Con il modello che legge
tutti i kind, le due soluzioni stanno entro un punto anche su questi testi.

**Che cosa vuol dire per la scelta su Presidio:** la qualità non decide. Decide il peso di una dipendenza (68 MB, le sue stranezze)
contro il codice da possedere (279 righe contro 819, e alla soluzione senza Presidio mancano ancora le regole per indirizzo web,
indirizzo di rete e data).

### Chiusura del passo 3

*Confermata dal maintainer il 2026-12-30, con l'indirizzo ancora aperto.*

- **Kind misurati:** `person`, `place`, `email`, `phone`, `card`, `tax_code`, `vat`. Gli ultimi due contando anche `id_code`.
- **Kind dichiarati:** tutti gli altri, con i numeri pubblicati.
- **`address`:** resta dichiarato finché una misura mirata non lo porta sopra la soglia (`experiments/pseudonymization/kinds/address`).
- **"Tutti i kind" sui testi strutturati** marca molte parole innocue (22,7 su 100): è un limite dichiarato, ripreso al passo 6.

### L'indirizzo, dopo la misura mirata

La misura è in `experiments/pseudonymization/kinds/address`. Due meccanismi insieme portano l'indirizzo sopra la soglia in sei coppie
su sei, con Presidio e senza.

| | Indirizzo come un solo tag, media | Coppia peggiore | Parole innocue marcate, al massimo |
|---|---|---|---|
| Prima | 77,6% | Italia 62,7% | 1,5 su 100 |
| Con due soglie nella lettura del modello | 91,8% | Italia 85,5% | 1,8 su 100 |
| Con due soglie e la forma dell'indirizzo per paese | 97,9% | Italia 96,4% | 1,9 su 100 |

- **Due soglie.** Un indirizzo comincia solo da una parola su cui il modello è molto sicuro (0,65), e si estende alle parole vicine
  anche quando lo è poco (0,01). Vale per ogni paese e costa un numero in più nella lettura.
- **La forma dell'indirizzo per paese**, come dato del modulo locale: serve a Italia, Spagna, Germania e Francia (da 3 a 11 punti).
  Per Regno Unito e Stati Uniti non guadagna il suo posto.
- **Sui testi pubblici** le due soglie da sole portano gli indirizzi dal 90-96% al 96-99,7%; le forme lì non aggiungono quasi nulla.

Tre limiti. `place` nel Regno Unito scende da 91,2% a 89,2%, appena sotto la soglia: nelle tabelle la città della cella vicina si
unisce all'indirizzo. Un tag indirizzo su cinque ora copre anche qualcosa oltre l'indirizzo (prima uno su dodici). E la forma
italiana della prova C aveva un difetto grave, ora corretto: su una parola molto lunga impiegava secondi.

`address` entra fra i kind misurati; `place` resta misurato con questa riserva, da sciogliere misurando la regola "non unire parole
attraverso le celle di una tabella".

---

## Passo 4. Lingua e paese

*Confermato dal maintainer il 2026-12-30, con le due proposte sulle domande aperte: `id_code` comprende `tax_code`, `vat` e
`identity_document`, e chi elenca solo `tax_code` ottiene solo i valori verificati; una policy con un kind nazionale è rifiutata se il
tenant non ha un paese.*

### La regola

**La lingua sceglie le parole. Il paese sceglie le forme.**

I significati sono quelli fissati dal maintainer: `language` è la lingua in cui la persona scrive, `country` è il paese di cui parla.
Un valore ciascuno.

| | Che cosa sceglie | Esempio |
|---|---|---|
| `language` | le etichette scritte nei tag, e le liste di parole del modulo di quella lingua | `<TELEFONO_1>` invece di `<PHONE_1>`; la lista dei nomi italiani |
| `country` | le forme nazionali: il prefisso e le scritture del telefono, i codici nazionali con le loro verifiche, la forma dell'indirizzo | il codice fiscale italiano, `06 1234 5678` letto come numero italiano, "via … 3, 20100 Milano" |
| nessuno dei due | il modello, che è multilingue, e le regole internazionali: e-mail, carta, IBAN, indirizzo web | |

Le misure lo confermano: la forma dell'indirizzo va per paese e non per lingua (Regno Unito e Stati Uniti scrivono indirizzi diversi
nella stessa lingua), e i codici nazionali sono per definizione del paese. Oggi la lingua, nel riconoscimento, sceglie poco: l'unica
lista che esiste è quella dei nomi italiani.

Segue che **un modulo locale è di un paese o di una lingua**, non di una coppia: `it` porta le liste, `IT` porta codice fiscale,
partita IVA, forma dell'indirizzo e telefono.

### Da dove arrivano i due valori

Dal più generale al più specifico; vince il più specifico: l'impostazione del tenant, la richiesta, il marcatore su una parte del
testo. Una parte marcata con un paese diverso è un testo a sé, mandato al recognizer per conto suo.

### Quando il paese manca

Girano solo il modello e le regole internazionali. I codici nazionali li trova comunque il modello, come `id_code`. Nessuna regola
nazionale gira "per tutti i paesi insieme": la prova B ha mostrato che così si marcano dati innocui.

### Come la scelta arriva ai riconoscitori

Ogni riconoscitore dichiara che cosa trova con un nome che porta il paese, quando è nazionale: "codice fiscale, Italia". La richiesta
al recognizer elenca ciò che vuole. Pandokos compone l'elenco dai kind della policy, dalla lingua e dal paese, leggendo il catalogo
che il recognizer pubblica.

- Con Presidio è il meccanismo standard: la richiesta porta l'elenco dei tipi (`entities`), e il campo lingua di Presidio resta fisso.
  Verificato: chiedendo e-mail e codice fiscale italiano gira solo la regola italiana.
- Senza Presidio è lo stesso elenco, filtrato dalla stessa tabella.
- Un paese nuovo è una riga in più, non una combinazione in più. Cade la proposta della prova C di scrivere la coppia nel campo
  lingua (`en-IT`), che obbligava ogni riconoscitore a elencare tutte le coppie.

Un difetto da coprire: Presidio ignora in silenzio un tipo che non conosce. Pandokos confronta l'elenco con il catalogo prima di
chiamare, come già deve fare per la regola "nessuna protezione solo promessa".

### Domande aperte del passo 4

1. **Che cosa ottiene una policy che elenca solo `tax_code`.** Solo i codici che la regola ha verificato (84% con il nome esatto), o
   anche quelli che il modello trova come `id_code`? La proposta: `id_code` comprende `tax_code`, `vat` e `identity_document`; chi vuole
   la protezione piena elenca `id_code`, chi elenca solo `tax_code` ottiene solo i verificati.
2. **Un tenant senza paese che elenca un kind nazionale:** si rifiuta la policy, o la si accetta con il solo modello?

---

## Passo 5. Un valore, un token

*Chiuso dal maintainer il 2026-12-31, con le decisioni riportate nelle ultime sezioni del passo. Seconda stesura: la prima aveva tralasciato le decisioni già prese nei capitoli 4, 5 e 10 della
[bozza precedente](recognition-boundary-high-level-design.md). Il maintainer ha chiesto di riprenderle e riadattarle: erano buone
come logica, e cambia solo dove vivono.*

### La regola

**Il recognizer dice che cosa è un valore. Pandokos confronta.**

Dentro un ambito lo stesso valore ha sempre lo stesso token. Sapere quando due scritture sono lo stesso valore è conoscenza, e sta
nel recognizer. Pandokos resta quello del passo 1, con un solo confronto uguale per ogni kind.

### Che cosa si riprende dalla bozza precedente

| Decisione della bozza | Capitolo | Nel nuovo disegno |
|---|---|---|
| Ciò che l'applicazione dichiara si cerca intero; i pezzi li decide l'applicazione (nome come testo unico, oppure nome e cognome) | 4.2 | **resta com'è** |
| Tre gradi di confronto: esatto, normalizzato (predefinito), simile | 4.2 | **resta com'è** |
| I nomi si confrontano senza accenti: "Nicolo" trova "Nicolò"; si restituisce il nome com'era | 4.2 | **resta com'è** |
| Una parola nota che è anche una parola comune ("Rosa"): da solo, Pandokos sostituisce ogni occorrenza; il comportamento fine è una scelta del tenant e richiede il recognizer | 4.3 | **resta com'è** |
| Il telefono ha una forma certa, quella internazionale; il paese dice come leggere un numero senza prefisso; non esiste "simile" per i telefoni | 4.4 | la logica resta; **cambia chi la esegue**: la libreria dei telefoni sta nel recognizer (passo 1), che restituisce la forma canonica |
| Errori di battitura nei nomi: funzione spenta se non richiesta; l'algoritmo sui caratteri sta in Pandokos, il giudizio nel recognizer | 4.5 | **resta com'è**; escono da Pandokos le due liste italiane |
| Termini, espressioni e valori da lasciare in chiaro del tenant | 4.6 | **resta com'è** |
| `NAME` e `SURNAME`: Pandokos non decide mai l'etichetta; la dice l'applicazione o il recognizer | 5 | **resta com'è** |
| Una persona trovata ha le sue parti, ciascuna con un ruolo; titoli, suffissi e iniziali restano in chiaro | 10.3 | **resta com'è** |
| La libreria per i nomi è `nameparser`, dentro il recognizer | 10.4 | **resta**, da rimisurare nelle cinque lingue |
| "Pandokos indica, il recognizer decide", per le parole note e per quelle simili, con le due regole su da che parte sbagliare | 10.5 | la logica resta; **il trasporto va ridisegnato** (vedi sotto) |
| Pandokos non deduce mai chi è chi; una persona esiste solo se l'applicazione la dichiara | 10.7 | **resta com'è** |

### La forma canonica

Per ogni valore trovato il recognizer può restituire, oltre a posizione e kind, la sua **forma canonica**. Pandokos la usa come
chiave del valore nell'archivio; quando non c'è usa il suo confronto generico.

| Kind | Forma canonica | Chi la calcola |
|---|---|---|
| telefono | quella internazionale: `+393420001234` | la libreria dei telefoni, con il paese |
| conto bancario, carta, codici nazionali | senza spazi né segni, in maiuscolo | la stessa libreria che li verifica |
| e-mail | in minuscolo | una riga |
| persona | **le sue parti**, una per parola, ciascuna con il ruolo; le maiuscole sono corrette solo nelle parole tutte minuscole o tutte maiuscole | regole e liste del modulo della lingua (`nameparser` è stato misurato e non adottato: vedi "Che cosa cambia nella proposta del passo 5") |
| indirizzo | nessuna | |
| ciò che trova solo il modello | nessuna | |

**Per le persone la forma canonica sono le parti, non una stringa.** L'identità resta della singola parola (un token per ogni parte),
perché è ciò che permette di non dedurre chi è chi. La libreria dà tre cose: dove comincia e finisce una parte ("De Luca" è una parte
sola, e così "de" da solo non entra mai nell'archivio), il ruolo, e la scrittura con le maiuscole giuste, che è ciò che viene
archiviato e restituito.

**Gli errori di battitura non si correggono nella forma canonica.** Correggere "Giovani" in "Giovanni" senza che l'ambito conosca un
Giovanni è indovinare: "Giovani" può essere un cognome. L'errore si corregge solo verso un nome che l'ambito conosce già, ed è la
funzione delle parole simili (capitolo 4.5), che c'è.

**Gli indirizzi restano senza forma canonica.** Le librerie che li normalizzano sono pesanti (gigabyte di dati) e irrigidirebbero il
recognizer. Lo stesso indirizzo scritto in due modi resta due valori. Da rivalutare più avanti.

### Le parole note: come viaggia la domanda

La decisione del capitolo 10.5 era: Pandokos segnala al recognizer le parole che ha trovato da solo, il recognizer risponde per
ciascuna "qui è un nome" o "non lo è". Vale solo per le due opzioni che il tenant accende. Il maintainer ha chiesto di valutare tre
modi di far viaggiare la domanda, e il 2026-12-31 ha **confermato il modo A, senza il token**.

| Modo | Che cosa attraversa la rete | Dove sta la logica del confronto | Il recognizer resta senza stato e senza dipendenze | Giudizio |
|---|---|---|---|---|
| **A. Pandokos manda il testo e le posizioni che ha trovato; il recognizer risponde con un verdetto per posizione** | niente che non sia già nel testo | in Pandokos, una volta sola | sì | **proposto** |
| B. Pandokos manda il testo e l'archivio dei valori noti dell'ambito; la logica è tutta nel recognizer | tutti i dati personali dell'ambito, in chiaro, a ogni chiamata | in due posti: Pandokos deve saper confrontare anche senza recognizer (passo 1) | sì, ma riceve l'archivio | scartato |
| C. Pandokos manda solo il testo ed espone un'API dei valori noti, che il recognizer chiama | gli stessi dati di B, su richiesta | nel recognizer, e in Pandokos per il passo 1 | no: dipende da Pandokos, con credenziali e una chiamata di ritorno | scartato |

**Perché A.** È lo schema classico "candidati, poi verifica": chi conosce i valori propone, chi conosce la lingua giudica. Il
recognizer resta una funzione pura: testo in ingresso, risposta in uscita. I valori dell'archivio, che Pandokos tiene cifrati con la
chiave del tenant, non escono mai: le posizioni indicano parole che il recognizer legge comunque nel testo.

**Che cosa viaggia, di preciso.** Per ogni parola: la posizione e un segno, "nota" oppure "simile". **Non il token**: al verdetto non
serve, il recognizer non sostituisce nulla (passo 1), e gli identificativi dell'archivio restano dentro Pandokos. Il recognizer
risponde, per posizione: "è un nome", "è un nome scritto male", "non è un nome qui". Pandokos applica.

**Perché non B e non C.** Entrambi portano fuori da Pandokos l'intero archivio di un ambito, verso un componente opzionale; B lo fa a
ogni chiamata, con un carico che cresce con l'ambito. Entrambi duplicano il confronto, perché Pandokos deve saperlo fare anche senza
recognizer. C in più crea una dipendenza circolare e un'API che espone valori personali.

**Che cosa comporta per Presidio.** La richiesta standard del servizio di Presidio non ha un campo per le posizioni. Con il modo A
serve quindi un punto d'ingresso nostro. Si aggiunge a tre mancanze già misurate nel servizio standard (l'errore silenzioso del
modello, il tipo sconosciuto ignorato in silenzio, nessun catalogo): al passo 6 va valutato se usare Presidio **come libreria dentro
un servizio nostro sottile**, invece del suo servizio HTTP. Il maintainer aveva posto la condizione "un servizio nostro solo se si
dimostra necessario": queste quattro sono la dimostrazione da discutere.

### Le sovrapposizioni

*Superato dal passo 6: le sovrapposizioni le risolve il recognizer, che restituisce tratti che non si sovrappongono; a Pandokos resta la regola di "Chi decide in un punto conteso". Il testo sotto è la prima stesura.*

Le risolve Pandokos, con una regola sola, da scrivere al passo 6. Le misure hanno detto che cosa deve fare: unire i tratti dello
stesso kind che si sovrappongono; fra kind diversi far vincere il più lungo; fra una regola e il modello sullo stesso tratto far
vincere il kind della regola; un valore noto vince su ciò che il modello trova al suo interno.

### Le prove del passo 5

| | Che cosa si misura | Criterio |
|---|---|---|
| **1. Forme canoniche dei numeri** | Lo stesso valore scritto in più modi, per kind e paese: quante volte le scritture arrivano alla stessa forma; quante volte due valori diversi arrivano alla stessa | la seconda deve essere zero |
| **2. `nameparser` nelle cinque lingue** | Sulle persone dei testi: le parti sono giuste (particelle, cognomi doppi, "Cognome Nome", titoli, iniziali)? I ruoli? Le maiuscole? Da sola e con le liste del modulo | per v0.7, in italiano, da sola non bastava |
| **3. Parole note sostituite sempre** | Le parti dei nomi trovati in un testo, cercate negli altri testi della stessa lingua: quante parole innocue vengono sostituite. Dice quanto costa il comportamento predefinito | un numero, per lingua |
| **4. Il verdetto sulle parole note e simili** | Il punteggio che il modello dà a una parola nota in un contesto dove è un nome e dove non lo è; lo stesso per una parola con un errore di battitura | mancava già nella bozza |
| **5. Errori di battitura senza le liste** | Quante volte una parola vera o il nome di un altro prende il token di un nome noto, nelle cinque lingue | decide se la funzione resta |
| **6. La forma canonica nel servizio di Presidio** | Che il campo arrivi intatto attraverso il servizio HTTP standard | sì o no |

### L'esito delle prove del passo 5

Le sei prove sono in `experiments/pseudonymization/kinds/{canonical,names,known}`, ciascuna con il suo README e i suoi limiti.

**1. Forme canoniche dei numeri: reggono, con tre correzioni.**

- Due valori diversi non arrivano mai alla stessa forma: zero casi per ogni codice e paese.
- La libreria da sola lascia punti, barre e trattini (codici fiscali USA: 27% delle scritture unite). Togliendo prima ogni segno si
  arriva al 100% per ogni codice. **La forma canonica è: togliere i segni, maiuscolo, poi la libreria.**
- Telefono con il paese giusto: 100%. Senza paese un numero nazionale non ha forma. **Con il paese sbagliato il 21-34% dei numeri
  nazionali diventa un altro numero valido** (fino all'82% per certe coppie di paesi). I numeri scritti con `+` restano giusti.
- Un valore con un carattere sbagliato riceve comunque una forma dalla libreria, non verificata. **La forma canonica si usa solo per
  i valori verificati dalla regola.**
- Casi da documentare: codici diversi con stessa forma e stesso kind (i tre codici fiscali USA); un numero reale con due kind (codice
  fiscale e partita IVA di un'azienda italiana); gli interni telefonici si perdono.

**6. Il servizio standard di Presidio cancella il campo previsto** (`recognition_metadata`) da ogni risposta. Un attributo in più
arriva intatto, ma per un dettaglio interno non documentato. Se un riconoscitore standard trova lo stesso valore del nostro, può
sopravvivere il suo e la forma si perde in silenzio.

**2. `nameparser`: non adottata.**

- I ruoli vengono dalle liste, non dalla libreria: senza liste 73-80% giusti, come una regola di posizione; un cognome da solo 0-3%.
- Sui confini, parola per parola, una regola di poche righe (spazi, più una lista di circa 40 particelle unite alla parola che
  segue) la eguaglia in quattro lingue su cinque: 99-100% sui testi.
- La libreria lascia in chiaro una persona quando il tratto ne contiene più d'una (11-17% di quei tratti; pochi casi, numero
  grossolano); la regola semplice mai.
- La libreria è migliore sui titoli (presi per nome nello 0-4% dei casi, contro 13-19% della regola senza lista di titoli) e in
  inglese.
- Maiuscole: non toccare mai una parola già a maiuscole miste; correggere solo le parole tutte minuscole o tutte maiuscole.

**3. Sostituire ogni occorrenza di una parola nota: accettabile per ambiti piccoli.** Testi di enciclopedia con almeno una
sostituzione sbagliata: 0,04-0,25% con 5 persone note, 0,2-0,9% con 20, 0,7-3,9% con 100, fino al 14,5% con 500. Le responsabili sono
parole comuni di 4-7 lettere ("dalla", "auch", "long", "más"). Nessuna protezione semplice vale: la lunghezza minima toglie poco e
perde nomi veri (fino al 27%); "solo con la maiuscola" perde ogni nome nei testi in minuscolo. La media nasconde l'ambito sfortunato:
un solo cognome ("Auch") fa l'85% del danno in tedesco.

Una scoperta: **"gli spazi non contano" crea errori propri sui nomi** ("per la" diventa Perla, "P. IVA" diventa Piva): quasi metà
delle sostituzioni sbagliate in una delle misure. La v0.7 nei nomi rispetta gli spazi.

**4. Il verdetto sulle parole note: si può calcolare dal modello, con resa modesta.** Tenendo il 99,7% dei nomi, il recognizer
rilascia il 47% degli usi comuni (71% se in minuscolo). Per rilasciarne il 90% bisogna accettare di lasciare in chiaro un nome su
dieci. La soglia che tiene il 99,7% è vicinissima a zero, e non è verificato che regga con un altro modello.

**5. Le parole simili senza le liste: no.** Senza liste di nomi, con 20 persone note l'1-2% delle volte il nome di un'altra persona
prende il token sbagliato (0,01% con le liste italiane), e 1-2 parole comuni ogni 1.000 vengono sostituite. Il recognizer risolve le
parole comuni (zero), **non** l'altra persona: il modello non distingue un errore di battitura da un altro nome vero. E il modello,
da solo, marca già il 99,6% dei nomi scritti male: la funzione aggiunge il token giusto, quasi nessuna protezione.

### Che cosa cambia nella proposta del passo 5

*Decisioni del maintainer del 2026-12-31. I punti 1, 2, 3 confermati come proposti; il 4 rovesciato; il 5 confermato e allargato.*

1. **Forma canonica:** segni tolti, poi la libreria; solo per i valori verificati dalla regola; per il telefono solo con un paese o
   con il `+`. Il paese dichiarato è un dato di cui ci si fida, e la documentazione lo dice.
2. **Nomi:** niente `nameparser`. Un token per parola; particelle e titoli sono dati del modulo della lingua; i ruoli solo dove il
   modulo ha le liste, altrove `NOME`. Due cognomi spagnoli sono due token.
3. **Confronto:** una parola nota si cerca come parola intera; spazi e punteggiatura si ignorano solo nei valori che contengono
   cifre.
4. **Parole note: il comportamento fine è quello predefinito**, quando c'è un recognizer. La proposta era di rimandarlo; il
   maintainer ha deciso il contrario. Pandokos indica le parole note che ha trovato, il recognizer dice per ciascuna se lì è un nome
   (modo A). La soglia si sceglie **per lingua**, con un vincolo: almeno il 99% dei nomi veri tenuti; dentro il vincolo, il massimo
   di parole comuni lasciate in chiaro. Senza recognizer resta "ogni occorrenza".
5. **Parole simili:** offerte solo dove il modulo della lingua ha le liste dei nomi. **Le liste si costruiscono anche per francese,
   tedesco, spagnolo e inglese**, da fonti pubbliche.

Conseguenza del punto 4 per il passo 6: il contratto ha bisogno, da subito, di un posto per le posizioni indicate da Pandokos. Il
servizio HTTP standard di Presidio non lo ha.

### Le liste dei nomi nelle altre lingue

*Misura in `experiments/pseudonymization/kinds/lists`. Il maintainer ha deciso il 2026-12-31: le liste dei nomi e delle parole comuni
si costruiscono per tutte le lingue dichiarate. Il guadagno numerico è piccolo, ma danno il miglior equilibrio fra i parametri.*

| Lingua | Fonte | Licenza letta | Stato |
|---|---|---|---|
| francese | INSEE: 49.000 nomi, 219.000 cognomi | Licence Ouverte 2.0 | utilizzabile, citando fonte e data |
| spagnolo | INE: 56.000 nomi, 87.000 cognomi | condizioni INE, uso commerciale ammesso | utilizzabile, citando INE e data |
| inglese | ONS (nati in Inghilterra e Galles): 39.000 nomi, 74.000 cognomi | Open Government Licence 3.0 | utilizzabile, citando la fonte |
| inglese | censimento USA 2020: 54.000 nomi, 157.000 cognomi | non trovata sulla pagina dei dati | **da confermare** |
| tedesco | ufficio di statistica svizzero (regione di lingua tedesca) e Wikidata (cittadini tedeschi) | uso libero con fonte; CC0 | utilizzabile; nessun conteggio ufficiale tedesco trovato |
| tutte | parole comuni: Tatoeba, come già per l'italiano | CC BY 2.0 FR | utilizzabile |

Scartato `names-dataset`: dichiara di derivare da una fuga di dati.

Con le liste, un'altra persona prende il token di una persona nota nello 0,00-0,03% dei casi con 20 persone note (senza liste
1,2-3,6%), e nello 0,01-0,15% con 100. Le persone di prova vengono da Wikidata, che le liste non hanno visto. Il tedesco ha il margine
minore (0,15% con 20 persone prese da un'altra fonte).

- Servono anche le parole comuni: con i soli nomi restano 0,2-0,6 parole comuni sostituite ogni 1.000; con le parole comuni zero.
- Le liste devono essere lunghe: 1.000 voci non bastano, il minimo è 30.000 per tipo. Peso: al più 1,5 MB compressi per lingua.
- Gli errori di battitura recuperati scendono dal 93-95% all'80-90%: più nomi in lista, più sbagli coincidono con un nome vero.
- Ruoli: un cognome da solo è riconosciuto nell'86-95% dei casi. I titoli vanno tolti prima ("Herr" e "Frau" sono anche cognomi).
- Le fonti ufficiali spesso non hanno accenti: la ricerca nelle liste ignora accenti e separatori.

**Decisioni successive (2026-12-31).**

- **L'inglese usa la sola fonte britannica** (ONS). Sulle parole simili è al livello dell'italiano: un'altra persona presa nello 0,02%
  dei casi con 20 persone note, 0,14% con 100; errori di battitura recuperati 87%. Sui ruoli è più debole per gli americani: un
  cognome da solo è riconosciuto nell'88% dei casi per i britannici e nel 73% per gli americani, e i nomi di vecchie generazioni
  (Bill, Donald, Keith) pesano poco in una lista di nati dal 1996. Il parere della comunità sulle fonti USA è chiesto nella issue
  pandokos/pandokos#265.
- **Limite minimo di portatori: 3, contati da una fonte che copre l'intero paese.** Un nome che nessun ufficio ha contato entra solo
  se è in Wikidata. È la soglia che ONS e ufficio svizzero applicano già; INSEE e INE partono più in alto. Per le quattro lingue
  nuove la regola non toglie nulla: mette per iscritto ciò che le fonti già fanno. La misura dice anche che un minimo non serve a
  togliere voci che non sono nomi: fra 980 voci lette appena sotto i tagli, nessuna era chiaramente un non-nome.
- **Le liste italiane restano come sono.** Vengono da pochi comuni, circa un italiano su cento: un residente lì vale un centinaio nel
  paese, e lo stesso limite toglierebbe 42.000 cognomi su 75.000 e 8,5 punti sul cognome da solo. Resta una domanda per il
  maintainer: 32.000 cognomi italiani hanno un solo residente nelle tabelle, e un terzo di questi ha due o tre parole, spesso il
  doppio cognome di una persona sola. I comuni li hanno pubblicati; se tenerli nel prodotto è una scelta sua.
- **Revisione dei madrelingua** chiesta nelle issue pandokos/pandokos#266 (inglese), #267 (francese), #268 (tedesco), #269 (spagnolo).

### La soglia del verdetto sulle parole note

*Misura in `experiments/pseudonymization/kinds/known` (sezione sulle soglie). Confermata dal maintainer il 2026-12-31: vedi in fondo alla sezione.*

Il maintainer aveva chiesto una soglia per lingua, con almeno il 99% dei nomi veri tenuti. La misura dice altro, e va detto chiaro:

- **Una soglia per lingua non guadagna nulla su una soglia unica**, e in tedesco viola il vincolo (98,3% dei nomi tenuti: un solo
  cognome, "Auch", fa 41 dei 50 nomi persi, e nella metà di scelta non c'era). Con poche decine di parole per lingua le cinque soglie
  inseguono il caso. La soglia unica tiene il 99,5% nella lingua peggiore.
- **La soglia unica, scelta con margine:** 1,8 su 100.000. Rilascia il 67% degli usi comuni così come si trovano nei testi (la cifra
  del 47% data prima comprendeva scritture costruite apposta: maiuscole, parola portata a inizio testo).
- **Fra il 99,7% e il 99,0% di nomi tenuti si guadagnano 8-9 punti di rilascio in tutto**, uno o due per decimo. Un decimo non si può
  mirare: le due metà dei testi differiscono di più.
- **Nessuna variante della regola vale:** soglie distinte per maiuscole e minuscole danno 4-6 punti con cinque numeri in più; la
  finestra sui vicini, la parola nota accanto e la lista delle parole comuni peggiorano o non cambiano nulla.
- **La soglia vicina a zero è stabile:** con altre tre copie del modello cambiano al più 3 verdetti su 7.500 nomi.

Effetto sui testi di enciclopedia, sostituzioni sbagliate ogni 1.000 parole, con 100 persone note:

| | it | en | fr | de | es |
|---|---|---|---|---|---|
| ogni occorrenza | 1,4 | 0,58 | 0,37 | 2,4 | 1,9 |
| con il verdetto, soglia unica | 0,19 | 0,14 | 0,20 | 0,23 | 0,80 |

Menzioni vere perse nei testi: 3 su 8.520.

**La domanda che decide più della soglia: a quali nomi si riferisce il 99%.** Qui è chiesto ai nomi più difficili: quelli che sono
anche parole comuni, scritti per un terzo in minuscolo. Chiedendolo a un nome qualunque la soglia sale di cento volte, le
sostituzioni sbagliate scendono a un terzo o meno (con 100 persone: it 0,09, en 0,01, fr 0,07, de 0,03, es 0,40), ma dei nomi che
sono anche parole comuni si tiene il 96%, e il 74-93% di quelli scritti da soli in minuscolo; le menzioni vere perse diventano 40 su
8.520.

**Deciso dal maintainer il 2026-12-31:** soglia unica per tutte le lingue, con il 99% chiesto ai nomi difficili. Nella stessa data:
le liste italiane restano come sono, cognomi con un solo residente compresi. **Il passo 5 è chiuso.**

---

## Passo 6. Il contratto, e come il sistema cresce

*Approvato dal maintainer il 2026-12-31. La prova è fatta e le decisioni che ha aperto sono prese: sono in "L'esito della prova del passo 6". Il passo 6 è chiuso.*

### La regola

**Il contratto è nostro, ed è la versione 2 di quello che c'è. Il motore sta dietro, e si può cambiare.**

### Una correzione al passo 2

Il passo 2 diceva: il recognizer è il servizio HTTP standard di Presidio, nella nostra immagine. Le misure fatte da allora dicono che
quel servizio non basta, in sei punti:

| | Che cosa manca al servizio standard di Presidio | Dove è stato misurato |
|---|---|---|
| 1 | Quando il modello fallisce risponde "nessun dato trovato" | prova D |
| 2 | Un kind sconosciuto nella richiesta è ignorato in silenzio | passo 4 |
| 3 | Non pubblica un catalogo di ciò che trova | passo 4 |
| 4 | Cancella dalla risposta il campo della forma canonica | passo 5, prova 6 |
| 5 | Non ha un posto per le parole indicate da Pandokos | passo 5 |
| 6 | Il paese del telefono è fissato all'avvio, non nella richiesta | passo 5, prova 6 |

E c'è un fatto che al passo 2 avevo trascurato: **un servizio nostro esiste già.** La v0.7 ha il suo server (531 righe, con le sue
prove) e il suo contratto pubblicato (`docs/reference/recognizer-contract.md`): limiti su ogni dimensione della richiesta, TLS
reciproco, tempo massimo dichiarato dal chiamante, coda limitata, errori a testo fisso, nessun pezzo di richiesta nei log. Il servizio
di Presidio non ha nessuna di queste cose. Sostituire il nostro con il suo voleva dire perderle e poi riscriverle attorno.

Quindi: **il server e il contratto restano i nostri; Presidio, se resta, è una libreria dentro il recognizer.** Non è scrivere un
server: è non buttare quello che c'è. La condizione del maintainer, "un servizio nostro solo se si dimostra necessario", è soddisfatta
dai sei punti.

Conseguenza: le due soluzioni in gara (con Presidio, senza Presidio) hanno **lo stesso contratto e lo stesso server**. Differiscono
solo nel motore. La scelta del passo 7 diventa un dettaglio interno del recognizer, che si può anche rovesciare in seguito senza
toccare Pandokos.

### Che cosa cambia dalla versione 1 alla 2

Resta tutto ciò che non è nominato qui: porte, salute, limiti, errori, TLS, posizioni contate in caratteri Unicode, il modello
dichiarato in ogni risposta.

**La richiesta dice che cosa vuole.**

```json
{"texts": ["Sono il dott. Mario De Luca, tel. 342 000 1234"],
 "language": "it", "country": "IT",
 "kinds": ["person", "phone"],
 "candidates": [[{"start": 14, "end": 19, "mark": "known"}]],
 "timeout_ms": 8000}
```

- `kinds` è obbligatorio e viene dalla policy. Un kind, una lingua o un paese che il recognizer non conosce è un errore che lo
  nomina, mai un silenzio.
- `language` e `country` sono facoltativi, con il significato del passo 4.
- `candidates` è facoltativo: le parole note o simili che Pandokos ha trovato da solo, per testo, con il segno `known` o `similar`.
  Mai un valore dell'archivio, mai un token.

**La risposta è definitiva.**

```json
{"model": {"name": "...", "digest": "sha256:..."},
 "results": [{
   "findings": [
     {"start": 8, "end": 27, "kind": "person", "parts": [
        {"start": 8, "end": 13, "role": "title"},
        {"start": 14, "end": 19, "role": "given"},
        {"start": 20, "end": 27, "role": "family"}]},
     {"start": 34, "end": 46, "kind": "phone", "canonical": "+393420001234"}],
   "verdicts": ["name"]}]}
```

- **Niente punteggi.** Quanto il modello debba essere sicuro è una scelta interna del recognizer.
- **I tratti non si sovrappongono**, come nella versione 1. Chi vince quando due cose cadono nello stesso punto è detto sotto, in
  "Chi decide in un punto conteso".
- `canonical` c'è solo per i valori verificati da una regola.
- `parts` c'è solo per le persone. I ruoli sono quattro: `given`, `family`, `name` (ruolo non noto), `title`. Pandokos scrive un
  token per ogni parte, tranne i titoli, che restano in chiaro.
- `verdicts` ha un verdetto per ogni candidato, nello stesso ordine: `name`, `misspelled`, `not_a_name`.

**Chi decide in un punto conteso.** *Riscritto dopo un'obiezione del maintainer: la prima stesura diceva insieme "decide il
recognizer" e "vince il valore noto a Pandokos", ed era una contraddizione.* In ogni punto del testo decide uno solo, e chi sia
dipende da una cosa: se Pandokos ha chiesto o no.

| Che cosa ha trovato Pandokos | Chiede? | Chi decide | Che cosa accade |
|---|---|---|---|
| Un valore noto che non è una parola di un nome: un telefono, un'e-mail, un codice, un termine del tenant | no: non c'è nulla in dubbio | Pandokos | lo sostituisce; ciò che il recognizer trova sovrapposto a quel tratto è scartato |
| Una parola nota di un nome ("Rosa", "Di Molfetta") | sì: la indica come candidato | il recognizer | Pandokos applica il verdetto, senza eccezioni |

Per un candidato i verdetti hanno questo effetto. *Corretto dopo la prova: la prima stesura parlava solo delle parole note, e
applicata alle parole simili avrebbe unito "Giovanna" a "Giovanni".*

| Verdetto | Su una parola **nota** | Su una parola **simile** a una nota |
|---|---|---|
| "è un nome" | Pandokos scrive il token che l'ambito ha già per quella parola | è il nome di un'altra persona: riceve un token suo, nuovo |
| "è un nome scritto male" | non si usa | è la parola nota con un errore: Pandokos scrive il token della parola nota |
| "non è un nome qui" | il valore noto **non** si applica | non si applica nulla |

Quando il verdetto è "non è un nome qui" vale ciò che il recognizer ha trovato in quel punto: un altro kind (il luogo "Molfetta")
oppure niente (la "rosa" fiore resta in chiaro).

Quando il verdetto è "è un nome", il recognizer garantisce di non restituire in quel punto un tratto **di un altro kind**: se lì il
modello vedeva anche un luogo, lo ha già scartato lui. Un tratto `person` che contiene il candidato è invece normale: il candidato è
una delle sue parti, come "Mario" nell'esempio sopra. *Corretto dopo la prova: la prima stesura diceva "nessun altro tratto", e
l'esempio stesso la contraddiceva.*

Pandokos non chiede mai e poi decide diversamente. Senza recognizer non c'è nessuno a cui chiedere: ogni occorrenza è sostituita.

**La descrizione è il catalogo.** `GET /v2/info` elenca le lingue, i paesi, e per ogni kind il livello (misurato o dichiarato) e dove
vale; dice in quali lingue sa giudicare le parole simili. È da qui che Pandokos sa quali kind accettare in una policy, e con quale
avviso.

**Incompatibile con la versione 1.** Pandokos 1.0 parla solo la 2; le due immagini escono insieme, come oggi.

### Che cosa si riprende dalla bozza precedente

| Decisione | Capitolo | Nel nuovo disegno |
|---|---|---|
| Una policy elenca sempre i suoi kind; un kind che l'installazione non sa trovare è rifiutato quando la policy è scritta | 6 | **resta com'è**; il catalogo viene dalla descrizione del recognizer |
| Senza policy, l'API diretta sostituisce solo ciò che l'ambito conosce | 6 | **resta com'è** |
| Il recognizer dà risposte definitive; i punteggi escono dal contratto | 10.1 | **resta com'è** |
| Un recognizer è: motore, un modello, moduli di lingua, moduli di paese | 14.1 | **resta**; un modulo è una cartella di dati (passo 2) |
| Tre modi di crescere: modulo di paese, modulo di lingua, un altro modello cioè un altro recognizer | 14.2 | **resta com'è** |
| Più recognizer insieme: disegnato, non costruito nella 1.0 | 14.3, 14.5 | **resta com'è** |
| I livelli `module`, `measured`, `declared` per lingua | 14.4 | **sostituiti** dai livelli per kind del passo 3: misurato (con lingue e paesi) o dichiarato |

### Il limite di "tutti i kind"

Con tutti i kind accesi il recognizer marca 7,3 parole innocue su 100 (circa 5 nelle conversazioni, 23 nei testi strutturati).
Non propongo un meccanismo nuovo. La regola già decisa basta: una policy elenca i suoi kind, e non esiste una scorciatoia "tutti". La
guida pubblica il numero e consiglia, per i testi strutturati, i kind misurati.

### Che cosa succede quando il recognizer non risponde

Come oggi: una chiamata la cui policy chiede un kind del recognizer, se il recognizer non risponde, è rifiutata. Nessuna protezione
solo promessa. Senza recognizer installato, una policy con quei kind non si può scrivere.

### La prova del passo 6

Una sola, ed è anche quella che serve al passo 7: **il contratto versione 2 costruito due volte dietro il server della v0.7**, una
con Presidio come libreria e una senza, con la stessa serie di prove del contratto. Si contano le righe nostre, le dipendenze, il
tempo, la memoria, e ciò che ciascuna non riesce a fare. I risultati di riconoscimento devono essere uguali a quelli già misurati.

### L'esito della prova del passo 6

Script, contratto scritto per intero e dati dei moduli sono in
[`experiments/pseudonymization/contract/`](../../experiments/pseudonymization/contract/README.md). Il codice del prodotto non è
stato toccato.

**Che cosa è stato costruito.** Un solo server (la copia di quello della v0.7, portata alla versione 2), un solo contratto, una sola
serie di 59 prove che interroga il recognizer dall'esterno. Dietro, tre motori:

| Motore | Che cos'è |
|---|---|
| **P** | Presidio usato come libreria, nella configurazione già misurata al passo 3 |
| **N com'era misurato** | senza Presidio, con le regole della v0.7 riscritte in Python (quello delle misure precedenti) |
| **N corto** | senza Presidio, con **le stesse forme di P** scritte come dati e lette da una libreria di espressioni regolari |

Il terzo motore non era previsto, e senza di lui il confronto sarebbe stato ingiusto verso la soluzione senza Presidio: le 639
righe di "N com'era misurato" sono il costo di aver ricopiato la v0.7, non il costo di rinunciare a Presidio.

**Tutti e tre passano le stesse 59 prove.** Il contratto nasconde davvero il motore.

#### Il confronto

| | P | N com'era misurato | N corto |
|---|---|---|---|
| Righe del motore | 80 | 657 | 18 |
| Righe di forme copiate dalle classi di Presidio (licenza MIT) | 0 | 0 | circa 85 |
| Pacchetti caricati in memoria | 42 | 6 | 6 |
| Spazio dei pacchetti caricati, MB | 278 | 172 | 172 |
| Memoria dopo l'avvio, MB | 752 | 683 | 684 |
| Pronto in, secondi | 6,3 | 5,9 | 6,3 |
| Testo breve, tutti i kind, tempo tipico in ms | 49 | 46 | 52 |
| Testo breve, solo `tax_code`, ms | 1,1 | 1,1 | 1,0 |
| Valore col kind giusto, tutti i kind, % | 82,7 | 80,9 | 82,7 |
| Valore coperto da qualcosa, % | 95,4 | 94,0 | 95,4 |
| Parole innocue marcate, % | 7,5 | 7,3 | 7,5 |

Comune ai tre: 1.051 righe di codice, 293 di dati, 314 di prove. Le differenze di tempo fra i motori sono più piccole della
differenza fra due giri dello stesso motore: il tempo è quasi tutto del modello. Quando è chiesto solo `tax_code` il modello non
viene eseguito affatto (verificato rompendo il modello: la risposta arriva lo stesso).

**N corto riproduce P.** Su 16.087 testi ne differiscono 78 (0,5%), e solo nei bordi: 76 indirizzi web e 2 conti bancari. I numeri
per kind e per paese coincidono al decimale. "N com'era misurato" differisce in 1.409 testi (8,8%) perché non ha regole per indirizzi
web, indirizzi di rete, date numeriche e targa britannica.

#### Che cosa fa Presidio, usato come libreria

- **Usato:** il registro dei riconoscitori, la classe "espressione più verifica", la soglia; la classe del telefono (che chiama la
  stessa libreria che usa N); e cinque classi sue così come sono: indirizzo web, indirizzo di rete (IP e MAC), data, targa britannica.
  Queste cinque sono l'unico riconoscimento che viene davvero da Presidio.
- **Non usato o aggirato:** la lingua, il motore linguistico, spaCy (che viene comunque importato), le parole di contesto, la
  configurazione YAML, il servizio HTTP.
- **Quattro difetti da coprire, ognuno con una riga nostra:** alla prima e-mail scarica una lista di domini da due siti; un pattern
  troppo lento o un'entità sconosciuta producono solo un avviso (un buco silenzioso, che il motore P trasforma in errore); un
  messaggio della classe IBAN può scrivere il valore nel log; la rimozione dei doppioni scarta un tratto del modello che sta dentro
  quello di una regola.
- **Un conflitto di dipendenze:** Presidio vuole `numpy` sotto la 2.5; l'immagine della v0.7 ha la 2.5.5.
- **Che cosa si perde lasciandolo:** le sue 81 classi per 18 paesi (46 con una verifica vera), le correzioni fatte da altri, un nome
  che i contributori conoscono. Per i nostri sei paesi le sue classi nazionali erano migliori delle nostre regole solo in tre casi
  (partita IVA tedesca, documento tedesco, documento spagnolo), già misurati al passo 3.
- **Che cosa resta anche senza:** `python-stdnum`, che verifica i codici di 90 paesi ed è già la base delle nostre regole.

**Crescere costa uguale nei tre motori.** Aggiungere il Portogallo (codice fiscale, partita IVA, telefono) è un file di dati di 9
righe; un kind nuovo trovato da un'espressione sono 4 righe di dati. In nessun caso serve codice. Il lavoro vero di un paese nuovo
sono i testi per misurarlo, e non dipende dal motore.

**Raccomandazione per il passo 7: lasciare Presidio e prendere "N corto".** Dà gli stessi risultati con meno codice nostro (18 righe
contro 80), 36 pacchetti in meno, circa 105 MB in meno, nessuno dei quattro difetti da coprire e nessun conflitto. In questo disegno
Presidio è diventato un adattatore attorno a regole che sono nostre. **L'argomento contrario più forte:** le circa 85 righe di
forme copiate oggi le mantengono altri; e un paese futuro che Presidio copre già (Polonia, Svezia, Corea) andrebbe copiato e seguito
da noi. Se la copertura di molti paesi mantenuta da altri è una priorità, tenere P è difendibile e il suo costo è modesto. Il
contratto nasconde la scelta: si può rovesciare dopo senza toccare Pandokos.

#### Un kind per parola: il numero che cambia

Nelle misure precedenti una parola poteva avere più kind, e un valore contava come giusto se uno di essi era il suo. Il contratto dà
a ogni parola un solo tratto. **Quello che viene trovato non cambia; l'etichetta sì.**

| | Kind giusto, prima → col contratto | Coperto | Innocue marcate |
|---|---|---|---|
| P | 88,2 → **82,7** | 95,44 → 95,42 | 7,48 → 7,47 |
| N com'era misurato | 86,9 → **80,9** | 94,02 → 94,00 | 7,29 → 7,28 |

Quasi nulla torna in chiaro (5 valori in tutto). Ma un'organizzazione viene chiamata persona, una targa viene chiamata codice, una
password viene chiamata conto. Le perdite maggiori sono nei kind dichiarati: conto bancario negli Stati Uniti da 83,2 a 42,8,
organizzazione in Italia da 57,4 a 27,0, veicolo in Italia da 48,4 a 12,9. Sono state provate quattro regole per scegliere fra due
kind in gara: "il più lungo, poi il più probabile", che è quella del disegno, è quella che perde meno.

Fra i kind misurati, chiesti insieme, tutti restano sopra 90 tranne uno: **`place` scende a 85,5 in Italia e a 87,6 nel Regno
Unito.** In Italia, su 249 luoghi: 213 sono chiamati luogo, 18 persona, 12 indirizzo, 6 restano in chiaro. Quindi il luogo è
sostituito nel 97,6% dei casi, ma con l'etichetta giusta solo nell'85,5%.

#### Altre cose emerse

- **Le parole note dentro un tratto più lungo.** Con solo `person` chiesto, tutte le 3.927 parole note sono tenute. Con tutti i kind
  chiesti scendono al 96,2–98,6%: le altre stanno dentro un tratto più lungo di un altro kind, quasi sempre un indirizzo ("via Rosa
  3"), e sono sostituite insieme a lui. Non restano in chiaro; ricevono il token dell'indirizzo e non quello della persona.
- **La forma degli indirizzi web di Presidio è lenta su testi ostili:** 2,7 secondi per 5.000 caratteri costruiti apposta; a 20.000
  supera il limite e la richiesta fallisce. "N corto" la copia e ha lo stesso difetto. Va riscritta o limitata, qualunque motore si
  scelga.
- **I limiti della v0.7 non tornano più con questo modello:** 20.000 caratteri chiedono circa 24 secondi con 2 thread, e il tempo
  predefinito è 30. Il limite di 60.000 caratteri non si può servire in quel tempo. Va rimisurato quando si costruisce.
- **Non misurato in questa prova:** TLS reciproco, coda, connessioni lente (sono copiati dalla v0.7, senza prove nuove); la
  correttezza di parti, ruoli e maiuscole dei nomi; i titoli nelle lingue diverse dall'italiano, scritti per la prova. Nessuna
  immagine è stata costruita: il peso dell'immagine è stimato dai pacchetti.

#### I punti che il disegno non diceva

Dove il disegno taceva su qualcosa di osservabile, la prova ha scelto l'opzione più semplice e l'ha segnata. I numeri sono quelli
del contratto di prova.

**Accettati come sono** (dettagli tecnici, coerenti con i passi già confermati):

| N. | Scelta |
|---|---|
| 1 | `kinds` può essere vuoto: tornano solo i verdetti |
| 2 | I candidati di un testo sono in ordine, non si sovrappongono, stanno nel testo e contengono una lettera; possono essere di più parole ("De Luca"); al massimo 4.096 per richiesta |
| 4 | `phone` senza paese: le regole trovano solo i numeri con il `+`; gli altri li trova il modello, senza forma canonica |
| 5 | Si cercano solo i kind chiesti. Quindi ciò che si trova di un kind può dipendere dagli altri chiesti: con solo `place` la città di un indirizzo è un luogo, con entrambi è dentro l'indirizzo |
| 6 | Il kind restituito è sempre uno di quelli chiesti. Con `id_code` e `tax_code` insieme, i codici verificati sono `tax_code`, gli altri `id_code` |
| 7 | `canonical` c'è per telefono, conto bancario, carta, codici nazionali, e-mail. Un codice senza cifra di controllo lo riceve sulla sola forma |
| 8 | Un tratto con `canonical` copre esattamente quel valore |
| 9 | A parità: prima il valore verificato, poi un ordine fisso dei kind per le regole, il kind più probabile per il modello |
| 10, 11 | Le parti non coprono tutto il tratto: iniziali, segni e parole senza lettere restano in chiaro. Una persona fatta solo di un titolo o di iniziali non è restituita. Un nome è spezzato a fine riga e ai segni `; : | ! ?`, virgolette, parentesi |
| 12 | Una parte può portare `canonical`: le sue maiuscole abituali |
| 13 | Senza lingua, o in una lingua senza liste, ogni ruolo è `name` |
| 14, 15 | Le due correzioni già riportate in "Chi decide in un punto conteso" |
| 17 | I candidati sono giudicati anche se `person` non è fra i kind chiesti |
| 18 | `similar` in una lingua senza liste è un errore che lo dice |
| 19 | I testi lunghi sono letti dal modello a pezzi di 512 token con 64 in comune; regole e tratti valgono sul testo intero |
| 20 | La forma del catalogo `/v2/info` |
| 21 | Un errore nomina l'elemento sconosciuto, troncato e mai scritto nei log |
| 22 | Un recognizer di sole regole, senza modello, non è descritto e non è costruito |

**Decisi dal maintainer il 2026-12-31** (cambiano ciò che vede chi usa il prodotto). Le tre proposte sono confermate:

| | Domanda | Decisione |
|---|---|---|
| A | La soglia dei kind misurati (90 su 100) conta il valore **sostituito** o il valore **con l'etichetta giusta**? Con un kind per parola i due numeri si separano | Conta il valore sostituito, che è ciò che il prodotto promette. L'etichetta giusta è un secondo numero, pubblicato nella guida. Così `place` resta misurato, con 97,6% sostituito e 85,5% con l'etichetta giusta in Italia |
| B | Punto 3. Un kind nazionale chiesto senza paese; un kind che in quel paese non esiste (la partita IVA negli Stati Uniti) | Senza paese: errore, come già deciso al passo 4. Kind che il paese non ha: **non** è un errore, semplicemente non c'è nulla da trovare, e il catalogo lo dice. La prova aveva scelto l'errore, che obbliga Pandokos a filtrare i kind per paese a ogni richiesta |
| C | Punto 16. Una parola nota dentro un tratto più lungo di un altro kind ("via Rosa 3") | Verdetto "non è un nome qui"; l'indirizzo resta intero ed è sostituito come indirizzo |

---

## Passo 7. Chi viene dalla v0.7, il motore, il piano

*Confermato dal maintainer il 2026-12-31. Il disegno è completo.*

### La regola

**Nessuno perde protezione senza saperlo. Ciò che l'aggiornamento non può dare da solo, lo dice prima.**

### Il motore: senza Presidio

La proposta è la raccomandazione uscita dalla prova del passo 6: **il recognizer non usa Presidio.** Usa il suo server, il suo
contratto, la lettura del modello già misurata, e regole scritte come dati: le forme (comprese le circa 85 righe prese dalle classi
di Presidio, con la sua nota di licenza MIT), `python-stdnum` per i codici nazionali, `phonenumbers` per i telefoni.

Da Presidio resta ciò che contava: la divisione "uno trova, l'altro sostituisce", l'idea di riconoscitore come "forma più verifica",
le forme stesse. Non resta il pacchetto, che in questo disegno era un adattatore.

Che cosa si accetta con questa scelta: le forme copiate le manteniamo noi; un paese nuovo si aggiunge scrivendo il suo file di dati,
anche quando Presidio lo avrebbe già. Il contratto nasconde il motore, quindi la scelta si può rovesciare senza toccare Pandokos.

### Che cosa si riprende dalla bozza precedente

| Decisione | Capitolo | Nel nuovo disegno |
|---|---|---|
| I valori archiviati dalla v0.7 non si convertono: a ogni chiamata Pandokos apre i valori dell'ambito e ne ricalcola in memoria la forma di confronto, con la regola nuova | 8 | **resta com'è** |
| Due valori vecchi che diventano uno solo: i testi nuovi ricevono il token con il numero più basso, ed entrambi i token continuano a essere ripristinati | 8 | **resta com'è** |
| Un telefono archiviato dalla v0.7 senza prefisso è letto come italiano, qualunque sia il paese della richiesta | 8 | **resta com'è** |
| L'aggiornamento scrive lingua `it` e paese `IT` nei tenant che già usano la pseudonimizzazione; i tenant nuovi partono senza | 13.6 | **resta com'è** |
| Un comando, da eseguire **prima** dell'aggiornamento, elenca le policy che chiedono un kind che l'installazione non saprà trovare | 9.1 | **resta, e conta di più**: vedi sotto |
| L'identità del recognizer è un'impronta sola che copre modello, regole e liste; Pandokos usa quella per la memoria delle risposte e per fissare il recognizer di fiducia | 11.6 | **resta com'è** |
| I nomi delle cose in una chiamata al modello (nome di uno strumento, nome di un campo) che contengono un nome di persona fanno rifiutare la chiamata; il controllo passa al recognizer | 11.6 | **resta**: quelle parole viaggiano come un testo in più della stessa richiesta, con `person` fra i kind |
| I pacchetti Go che trovano i dati sono cancellati, non tenuti accanto; una prova del repository fallisce se una lista o una regola di una lingua ritorna | 11.6, 9.2 | **resta, più largo**: esce da Pandokos tutto ciò che trova, anche e-mail, telefono, carta e conto |
| "Le stesse risposte, alla lettera" fra regole Go e recognizer | 11.5 | **cade**: il modello è un altro, le risposte non possono essere identiche. Resta il confronto dei numeri |
| L'italiano entro un punto dalla v0.7, o il maintainer accetta la differenza | 9.2 | **resta com'è**, misurato sul corpus pubblicato con la v0.7 |

### Che cosa cambia per chi usa la v0.7

| Chi | Che cosa cambia | Che cosa fare |
|---|---|---|
| Tutti | Il recognizer della v0.7 non funziona con la 1.0 | Aggiornare le due immagini insieme, come sempre |
| Chi ha il recognizer | Usa circa 700 MB invece di 350 | Portare il limite di memoria a 1.000 MB |
| Chi protegge testi italiani | Nulla: l'aggiornamento scrive `it` e `IT` | Controllarli |
| Chi ha policy archiviate | I kind rinominati (`iban` diventa `bank_account`, `birth_date` entra in `date`) sono tradotti dall'aggiornamento | Nulla |
| Chi scrive policy da file o da programma | Una policy senza `kinds`, o con un nome vecchio, è rifiutata | Elencare i kind con i nomi nuovi |
| Chi chiama l'API diretta senza policy | Sono sostituiti solo i valori già noti | Scrivere una policy |
| Chi dichiara nomi che sono anche parole comuni | Con il recognizer, è lui a dire se in quel punto è un nome. Senza, sono sostituiti ovunque | Nulla |
| **Chi protegge un qualsiasi kind senza recognizer** | **Nella v0.7 Pandokos trovava da solo e-mail, telefoni, carte, conti, codice fiscale e partita IVA. Nella 1.0 trova solo il recognizer: le chiamate sotto quelle policy sono rifiutate** | **Installare il recognizer prima dell'aggiornamento** |

L'ultima riga è l'unica che può fermare un servizio, ed è più larga che nella bozza precedente: là riguardava solo codice fiscale e
partita IVA, qui riguarda ogni kind. È la conseguenza diretta del passo 1. Lasciar passare la chiamata senza cercare sarebbe peggio:
è ciò che Pandokos promette di non fare mai. Per questo il comando che elenca le policy interessate è il primo punto della lista
dell'aggiornamento.

### Il piano

Una nuova epica 17, di quattro sprint, al posto dei cinque della bozza precedente. **La v1.0.0 viene firmata quando è finita.**

| Sprint | Che cosa consegna | Prima di andare avanti |
|---|---|---|
| 17.1 Il recognizer nuovo | Server e contratto versione 2, motore senza Presidio, moduli di dati per sei paesi e cinque lingue, liste dei nomi con le loro attribuzioni. Cresce **accanto** a quello della v0.7 | Kind misurati sopra la soglia in ogni lingua e paese; italiano entro un punto dalla v0.7; tempo e memoria; limiti rimisurati; forma degli indirizzi web non più lenta |
| 17.2 Pandokos lo usa | Il contratto nuovo, lingua e paese, policy che elencano i kind, candidati e verdetti, forma canonica nel confronto. Tutto ciò che trova esce dal binario | Una prova del repository fallisce se una regola o una lista ritorna |
| 17.3 Pandokos da solo | Valori noti e dichiarati senza recognizer, parole simili, termini del tenant | |
| 17.4 Aggiornamento, prova e 1.0 | Aggiornamento dalla v0.7 con il comando preventivo, numeri e carico ripetuti, revisione di sicurezza, documenti, traduzione di questo disegno | |

**Perché quest'ordine.** Prima ciò che può fallire: se il recognizer nuovo fosse troppo lento, o l'italiano peggiorasse troppo, lo
sapremmo prima di toccare Pandokos. Nel primo sprint Pandokos continua a usare il recognizer vecchio; il secondo fa il cambio. Così
`main` funziona dopo ogni sprint. Il modulo italiano non è più uno sprint a sé, perché ora un modulo è una cartella di dati.

**Che cosa dell'epica 10 va rifatto.** Solo ciò che queste modifiche toccano: la prova di aggiornamento, il carico delle chiamate
protette, la revisione di sicurezza del modulo e del recognizer, i documenti.

**Cose piccole rimaste aperte, che entrano nel disegno degli sprint:**

- `python-stdnum` ha licenza LGPL. È usato come dipendenza non modificata dentro l'immagine del recognizer, che già porta le note
  delle licenze. Pandokos è Apache 2.0 e non la incorpora.
- L'insieme pubblico MultiNERD (licenza non commerciale) è servito solo a misurare e non entra nel prodotto.
- Lo stesso valore con due kind possibili (codice spagnolo DNI o NIE, codici statunitensi): un ordine fisso nel modulo del paese.
- La riserva su `place` nelle tabelle (la città della cella vicina): si misura nello sprint 17.1.
- Le risposte alle richieste di parere aperte nel progetto (265–269) si raccolgono fino allo sprint 17.1.
