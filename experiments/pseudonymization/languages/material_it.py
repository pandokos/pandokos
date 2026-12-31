"""Invented Italian material. "|" separates names; one sentence per line."""


def lines(s):
    return [x.strip() for x in s.strip().split("\n")]


M = {"choose": {
    "common": "Giulia|Marco|Francesca|Alessandro|Chiara|Matteo|Sara|Lorenzo|Martina|Davide|Elena|Simone|Valentina|Andrea|Federica|Luca|Silvia|Stefano|Paola|Roberto|Ilaria|Antonio|Giorgia|Riccardo|Monica",
    "word": "Viola|Fiore|Stella|Rosa|Leone|Gioia|Celeste|Franco|Bruno|Vittoria",
    "foreign": "Andrei|Ioana|Arben|Fatima|Youssef|Mei|Olena|Priya|Rowena|Mohamed|Amadou|Blerina|Rahim|Yesenia|Dragan",
    "short": "Ale|Fede|Vale|Giò|Simo|Ste|Robi|Manu|Franci|Teo",
    "s_common": "Rossi|Russo|Ferrari|Esposito|Bianchi|Romano|Colombo|Ricci|Marino|Greco|Conti|Mancini|Giordano|Rizzo|Lombardi|Moretti|Barbieri|Santoro|Mariani|Rinaldi|Caruso|Ferrara|Galli|Longo|Gentile|Martinelli|Vitale|Serra|Coppola|Marchetti",
    "s_word": "Costa|Fontana|Gallo|Monti|Riva|Villa|Sala|Grasso|Basso|Piras",
    "s_foreign": "Popescu|Hoxha|El Amrani|Chen|Kovalenko|Singh|Dela Cruz|Ndiaye|Hossain|Quispe",
    "s_particle": "De Luca|De Santis|Di Stefano|Lo Presti|Dalla Valle",
    "famous": "Luca Argentero|Monica Bellucci|Andrea Romano|Sara Simeoni|Elena Ferrante|Paola Cortellesi|Antonio Conte|Roberto Mancini|Marco Masini|Simone Biles",
    "regions": [{
        "streets": "Via Roma|Via Giuseppe Garibaldi|Via Dante Alighieri|Viale dei Tigli|Viale Europa|Piazza della Repubblica|Piazza San Michele|Corso Italia|Corso Vittorio Emanuele II|Largo Augusto|Vicolo Stretto|Via delle Magnolie|Via XX Settembre|Via Alessandro Volta|Strada Vecchia di Pino|Via dei Mille|Piazzale Kennedy|Via Cavour|Lungomare Colombo|Via Monte Bianco|Contrada Serre Alte|Via IV Novembre|Borgo San Lorenzo|Viale della Libertà|Via Leonardo da Vinci|Salita del Carmine|Via Enrico Fermi|Via San Rocco|Piazza Mazzini|Via della Fornace",
        "cities": "Milano:201##|Torino:101##|Bologna:401##|Firenze:501##|Bari:701##|Catania:951##|Verona:371##|Padova:351##|Brescia:251##|Parma:431##|Lecce:731##|Rimini:479##|Sassari:071##|Cuneo:121##|Matera:751##|Rovigo:451##|Sesto San Giovanni:200##|Cinisello Balsamo:200##|Busto Arsizio:210##|Vigevano:270##",
        "numbers": "{n}|{n}|{n}|{n}|{n}/A|{n} int. 3|{n}/2|n. {n}",
        "layouts": "{s} {n}, {z} {c}|{s} {n}, {z} {c}|{s} {n}, {c}|{s} {n} {c}|{s} {n}|{s}, {n} - {z} {c}|{s} {n}, {z}|{s}, {c}",
        "abbrev": "Via=v.|Viale=v.le|Piazza=p.zza|Corso=c.so|Piazzale=p.le",
    }],
    "person": lines("""
ciao sono {P}, volevo sapere se il mio ordine è partito
Buongiorno, mi chiamo {P} e avrei bisogno di un appuntamento
ho mandato tutto a {G} ieri
{G} mi ha detto di scrivervi qui
scusate il ritardo, sono {G}
la prenotazione è a nome {P}
potete mettere il pacco a nome di {P}?
Il referto è per {P}, può ritirarlo mio marito?
Dott. {S}, le scrivo per la ricetta
buonasera dottoressa {S}, il bambino ha ancora la febbre
ho parlato con il sig. {S} stamattina e mi ha detto di aspettare
{G} non riesce a venire alle 15, si può spostare?
domani passa {G} a ritirare
confermo per {G} e {G} sabato sera
Sono il figlio della signora {S}, la mamma non sente bene al telefono
Amministratore buongiorno, sono {S} del terzo piano
il condomino {S} lascia sempre il portone aperto
{P} ha pagato la rata, controllate per favore
in allegato il certificato di {P}
chiedo ferie dal 3 al 10, grazie. {P}
ciao {G}, ti giro il turno di giovedì
{G}, puoi richiamarmi quando hai un attimo?
grazie mille {G}!
volevo ringraziare {G} per la gentilezza in negozio
il bonifico l'ha fatto {P} dal suo conto
l'intestatario del conto è {P}
in famiglia anche {G} ha la stessa tessera
la macchina passa a ritirarla {G}, che abita con me
Nome: {P}
paziente: {P}
richiesta di rimborso per {P}, manca qualcosa?
chi mi risponde? prima c'era {G}
mi avete passato la signora {S} ma è caduta la linea
il tecnico {S} doveva arrivare alle 9
{S}, interno 4, caldaia in blocco di nuovo
per la busta paga di {P} c'è un errore sulle ore
{P} non ha ricevuto il cedolino
ho sostituito {G} in cassa, segnate le mie ore
c'è {G}?
sono di nuovo io, {G}
il cane di {G} abbaia tutta la notte
la delega è firmata da {P} a favore di {P}
oggi accompagno {G} alla visita
ieri {G} ha chiamato due volte senza risposta
buongiorno, chiamo per conto di {P}
{S} ha disdetto la lezione di pilates
il vaso rotto è di {S}, non mio
potete segnare anche {G} per la cena aziendale?
a che ora finisce {G} oggi?
se vedi {G} digli che ho le chiavi
la carta è intestata a {P} e non funziona
ricevuta intestata a {P} grazie
abbiamo due schede, una per {P} e una per {G}
ditelo a {G} che il divano arriva giovedì
ok allora chiedo a {G}
con la presente io sottoscritto {P} comunico il recesso
il preventivo mandatelo alla signora {S}
la dott.ssa {S} riceve anche il venerdì?
perfetto, a domani. {G}
{G}? {G}? rispondete per favore
a casa con me c'è {G}, sei anni
nella stessa classe c'è anche {G}
il corriere ha consegnato a un certo {S}
vorrei disdire il contratto intestato a {P}
l'assegno è di {P}
{P}
avvisate {G} che la riunione è annullata
scrivo per conto di {P}, in ospedale dalla settimana scorsa
ma il signor {S} c'è il sabato?
si è liberato un posto per {G}?
"""),
    "address": lines("""
abito in {A}
il mio indirizzo è {A}
spedite a {A} grazie
la consegna va fatta in {A}
mi sono trasferito, ora sto in {A}
Indirizzo di fatturazione: {A}
c'è una perdita d'acqua in {A}
potete venire domani in {A}?
{A}
vi mando l'indirizzo nuovo {A} così aggiornate
il pacco risulta consegnato ma in {A} non è arrivato niente
sono {P}, abito in {A}
per {P}, {A}
il citofono è {S}, {A}
la signora {S} si è spostata in {A}
ritiro possibile in {A} dopo le 18
l'ascensore di {A} è di nuovo fermo
ho la residenza in {A} ma il domicilio è un altro
il tecnico può passare in {A} tra le 9 e le 12?
mandate la tessera a {A} per favore
la sede di lavoro è in {A}
vorrei cambiare indirizzo: {A}
davanti al civico di {A} c'è un furgone in doppia fila
ordine n. 3 da consegnare in {A}
a {G} serve il medico a domicilio in {A}
il mio ambulatorio di riferimento è quello di {A}
la caldaia da controllare è in {A}
scusate, l'indirizzo corretto è {A} non quello di prima
ci vediamo sotto casa, {A}
fate suonare due volte, {A}
la multa è arrivata in {A} ma non abito più lì
per la fattura usate {A}
i documenti sono da recapitare a {P}, {A}
ho prenotato il ritiro dei mobili in {A}
condominio di {A}, scala B, luci spente
l'immobile in {A} è quello del mutuo
potete inviare l'estratto conto cartaceo a {A}?
taxi per le 6 in {A}
il fioraio deve consegnare in {A} entro mezzogiorno
in {A} il portiere c'è solo la mattina
"""),
    "trap": lines("""
Le viole in balcone sono già fiorite
Il fiore all'occhiello del negozio è il servizio
Guarda che stella cadente ieri notte
Il colore rosa non c'è più in taglia media
Al circo c'era un leone enorme
Che gioia sentirvi, davvero
Il divano lo vorrei celeste
La spedizione è in porto franco?
Il pane è bruno e croccante
Che vittoria la partita di domenica
La costa è tutta nuvolosa oggi
La fontana del cortile perde
Il gallo dei vicini canta alle cinque
Sui monti ha già nevicato
La riva del fiume è franata
La villa è in vendita da mesi
La sala riunioni è occupata
Il latte intero è troppo grasso per me
Parla più a basso volume per favore
La strada è chiusa per lavori
In piazza c'è il mercato del giovedì
Il corso di aggiornamento inizia a marzo
La via più semplice è rifare la domanda
Ad aprile scade l'assicurazione
Maggio è pieno di ponti
A Natale restate aperti?
Per Pasqua chiudiamo tre giorni
Il Ramadan quest'anno cade prima
Ferragosto lavorate?
Ho il morbo di Crohn e devo evitare il glutine
La visita per il Parkinson quando si può fare?
Serve il ticket per l'holter
Il diabete di tipo 2 richiede il piano terapeutico
L'allergia alla polvere è peggiorata
Il geometra non si è fatto vivo
L'amministratore deve convocare l'assemblea
Il responsabile risorse umane è in ferie
Cerchiamo un magazziniere part time
Il nuovo cassiere comincia lunedì
Ho ordinato una Moka Bialetti
La Vespa non parte più
Excel mi si blocca quando salvo
Avete lo scontrino di Esselunga?
La lavatrice Candy fa rumore
Vorrei le scarpe Geox numero 39
Il Kindle non si carica
Ho installato Teams ma non sento niente
La Panda ha la spia accesa
Con Spid non riesco ad accedere
La Nutella è finita
Il totale è 1.250 euro in tre rate
Mancano 12,50 sul rimborso
Ho già versato 300 euro di acconto
La quota condominiale è salita del 4%
Il codice della porta non va
La corsia preferenziale è a pagamento
L'IBAN ve lo mando dopo
La pratica 48 risulta ancora aperta
Una margherita e due marinare da asporto
L'aurora boreale si vedeva anche da qui
Ho la speranza di chiudere entro venerdì
Il tono era allegro ma la sostanza no
La grazia del mobile sta nelle gambe sottili
Il salvatore della serata è stato il generatore
Siete stati un diamante, grazie
Ho una perla di saggezza per voi
La gemma della rosa si è spezzata
Serve una scala lunga per il lucernario
Il monte ore di permessi è esaurito
La fontanella del parco è rotta
"""),
    "plain": lines("""
Buongiorno, a che ora aprite?
Il pacco non è ancora arrivato
Potete mandarmi il preventivo?
Grazie mille, gentilissimi
Ho sbagliato taglia, posso fare il cambio?
La fattura non si apre
Mi serve un appuntamento urgente
Non riesco a fare il login
La password è scaduta
Il riscaldamento non parte da stamattina
Ok perfetto, a domani
Scusate il disturbo di domenica
Quanto costa la spedizione espressa?
Ho la febbre a 38 e mezzo
Vorrei disdire l'abbonamento
La carta è stata rifiutata
Potete richiamarmi dopo le 17?
Il bancomat ha trattenuto la tessera
Ci sono posti liberi sabato?
Allego la foto del danno
Ho perso lo scontrino
Il modulo va firmato in originale?
L'acqua in cantina è salita ancora
Non ho capito la voce in bolletta
Il turno di notte è confermato?
Vorrei il doppio pagamento stornato
La ricetta è pronta?
Il prodotto è arrivato rotto
Quando parte il saldo?
Niente, ho risolto da solo
Posso pagare alla consegna?
La linea cade ogni cinque minuti
Manca un pezzo nella scatola
Serve la tessera sanitaria?
Il cancello resta aperto da ieri
Siete aperti in pausa pranzo?
Ho bisogno del certificato di malattia
Non trovo più la conferma d'ordine
Mi fate sapere entro oggi?
Tutto bene, grazie
"""),
    "city": lines("""
Spedite anche a Milano?
Domani sono a Torino per lavoro
Il negozio di Bologna è ancora aperto?
Da Firenze quanto ci mette il corriere?
Avete un centro assistenza a Bari?
Il treno per Verona è in ritardo
A Parma nevica
Torno da Lecce giovedì
La filiale di Brescia non risponde
Mi trasferisco a Padova il mese prossimo
"""),
}, "measure": {
    "common": "Anna|Giuseppe|Laura|Francesco|Elisa|Giovanni|Alessia|Paolo|Claudia|Fabio|Roberta|Emanuele|Beatrice|Nicola|Noemi|Gabriele|Cristina|Daniele|Michela|Tommaso|Barbara|Massimo|Ludovica|Pietro|Manuela",
    "word": "Aurora|Margherita|Gemma|Perla|Allegra|Speranza|Libero|Felice|Grazia|Salvatore",
    "foreign": "Mihai|Alina|Ergys|Khadija|Hassan|Xiaoling|Oksana|Gurpreet|Maricel|Mostafa|Ousmane|Anisa|Shahid|Milagros|Nkechi",
    "short": "Peppe|Lollo|Betta|Ila|Dani|Gabri|Cri|Tommy|Bea|Nico",
    "s_common": "De Angelis|Ferri|Fabbri|Pellegrini|Palumbo|Sanna|Farina|Gatti|Monaco|Morelli|Testa|Giuliani|Benedetti|Barone|Rossetti|Caputo|Montanari|Guerra|Palmieri|Bernardi|Martino|Fiorentino|Amato|Silvestri|Mazza|Carbone|Pellegrino|Ferretti|Orlando|Zanella",
    "s_word": "Ferro|Lupo|Volpe|Colonna|Bosco|Valle|Neri|Sorrentino|Castello|Pane",
    "s_foreign": "Ionescu|Shehu|Benali|Wang|Shevchenko|Kaur|Santos|Diop|Akter|Huaman",
    "s_particle": "Del Vecchio|Della Rocca|La Manna|D'Amico|Li Causi",
    "famous": "Giovanni Bosco|Francesco Amato|Paolo Fox|Nicola Savino|Tommaso Paradiso|Pietro Castello|Barbara Palombelli",
    "regions": [{
        "streets": "Via Giacomo Matteotti|Via Guglielmo Marconi|Via Giuseppe Verdi|Viale dei Platani|Viale Trieste|Piazza del Popolo|Piazza Santa Lucia|Corso Umberto I|Corso Francia|Largo della Pace|Vicolo del Forno|Via dei Ciliegi|Via XXV Aprile|Via Antonio Gramsci|Strada dei Colli Alti|Via Aldo Moro|Piazzale Stazione|Via Manzoni|Lungarno Pacinotti|Via Monviso|Contrada Piana dei Greci|Via Primo Maggio|Borgo Pio|Viale delle Querce|Via Galileo Galilei|Salita Santa Caterina|Via Don Minzoni|Via Sant'Agata|Piazza Castello|Via del Lavatoio",
        "cities": "Roma:001##|Napoli:801##|Palermo:901##|Genova:161##|Venezia:301##|Messina:981##|Trieste:341##|Taranto:741##|Modena:411##|Perugia:061##|Pescara:651##|Trento:381##|Ancona:601##|Udine:331##|Potenza:851##|Asti:141##|Reggio Emilia:421##|Torre del Greco:800##|San Benedetto del Tronto:630##|Foligno:060##",
        "numbers": "{n}|{n}|{n}|{n}|{n}/B|{n} int. 7|{n} bis|n° {n}",
        "layouts": "{s} {n}, {z} {c}|{s} {n}, {z} {c}|{s} {n}, {c}|{s} {n} {c}|{s} {n}|{s}, {n} - {z} {c}|{s} {n}, {z}|{s}, {c}",
        "abbrev": "Via=v.|Viale=v.le|Piazza=p.zza|Corso=c.so|Piazzale=p.le",
    }],
    "person": lines("""
salve, {P} qui, ho un problema con l'ultima bolletta
mi presento: {P}, nuovo inquilino del secondo piano
{G} vi ha già mandato la foto?
l'ho consegnato a {G} venerdì
pronto? sono {G}, non riesco a chiamare
appuntamento delle 10 a nome {S}
vorrei prenotare un tavolo a nome {P}
le analisi di {P} sono pronte?
egregio dott. {S}, le invio gli esami
dottore sono la mamma di {G}, ha tossito tutta la notte
il rag. {S} mi aveva promesso il conteggio
{G} oggi non va a scuola, serve il certificato
passo io al posto di {G}
al corso partecipano {G} e {G}
sono la moglie del signor {S}
gentile amministratore, qui famiglia {S}, infiltrazione in bagno
quelli del quinto, i {S}, hanno di nuovo il cane sul pianerottolo
avete registrato il pagamento di {P}?
vi inoltro il documento di {P}
richiedo un permesso per giovedì pomeriggio. {P}
ehi {G} mi copri domenica?
{G} scusami, arrivo tra dieci minuti
buon compleanno {G}
un complimento a {G} del banco salumi
l'F24 l'ha versato {P}
il mutuo è cointestato a {P} e {P}
uno di famiglia, {G}, ha già un conto da voi
al posto mio il telefono lo ritira {G}
Cognome e nome: {P}
assistito: {P}
pratica di {P}, a che punto siamo?
l'altra volta mi ha seguito {G}
potete passarmi la sig.ra {S}?
l'idraulico {S} non si è presentato
qui {S}, scala A: la luce delle scale è fulminata
nel prospetto ore di {P} manca il sabato
il badge di {P} non apre la porta
ho fatto il turno di {G}, avvisate l'ufficio
{G} è lì con voi?
rieccomi, {G}
la bici di {G} è ancora nell'androne
io {P} delego {P} al ritiro
porto {G} dal pediatra alle 17
{G} ha già spiegato tutto ieri al telefono
scrivo a nome di {P} che non usa whatsapp
{S} annulla la pulizia dei denti
la raccomandata era per {S}
aggiungete {G} alla lista per il pranzo
fino a quando resta {G} in negozio?
se passa {G} dategli la busta
la polizza è a nome di {P} ma la rata la pago io
fattura a {P}, per cortesia
due iscrizioni: {P} e {G}
fate sapere a {G} che gli occhiali sono pronti
va bene, sento {G} e vi confermo
il sottoscritto {P} chiede copia del contratto
preventivo da intestare al sig. {S}
la prof.ssa {S} riceve online?
saluti, {P}
{G}!! il forno fa fumo
con noi c'è anche {G}, due anni
di solito la porta {G} in palestra
il rider ha chiesto di un certo {S}
chiudete l'utenza intestata a {P}, è venuto a mancare
il modulo l'ha compilato {P}
{P} presente
dite pure a {G} di non aspettarmi
per motivi di salute {P} non riesce a venire allo sportello
il geometra {S} è in cantiere oggi?
c'è ancora un posto per {G} al campus?
"""),
    "address": lines("""
sto in {A}
l'indirizzo per la spedizione è {A}
mandatelo pure a {A}
la spesa va portata in {A}, terzo piano
abbiamo traslocato in {A}
Residenza: {A}
si è rotto il tubo del gas in {A}
quando potete passare da {A}?
indirizzo {A}
aggiornate l'anagrafica con {A}
in {A} il corriere non trova il campanello
mi chiamo {P} e vivo in {A}
intestare a {P} - {A}
sul campanello c'è scritto {S}, {A}
i {S} di {A} chiedono la copia del bilancio
lascio la chiave al bar, {A}
il portone di {A} non si chiude
il domicilio per la visita fiscale è {A}
serve un elettricista in {A} appena possibile
il bancomat nuovo lo ricevo a {A}?
lavoro in {A} e posso ritirare in pausa
nuovo recapito: {A}
in {A} hanno lasciato i sacchi sul marciapiede
il reso lo ritirate in {A}?
{G} ha bisogno dell'infermiera in {A}
la farmacia di turno è quella in {A}?
perdita dal tetto allo stabile di {A}
attenzione, il civico giusto è {A}
passa a prendermi in {A}
consegna al portiere di {A}
la contravvenzione riporta {A}, è sbagliato
dati per la ricevuta: {P}, {A}
raccomandata da inviare a {P} presso {A}
il montaggio della cucina è in {A} giusto?
assemblea nel cortile di {A} alle 21
la casa da assicurare è in {A}
il libretto di assegni speditelo a {A}
ambulanza privata per le 8 da {A}
torta da portare a {A} per le 16
in {A} manca l'acqua da due ore
"""),
    "trap": lines("""
Questa aurora sul mare era incredibile
Ho piantato le margherite in giardino
Il salvatore di turno non si è visto
La speranza è che arrivi prima di Pasquetta
Che allegra confusione in negozio
Il posto è libero o è occupato?
Sono felice di come è andata
La perla di quell'anello si è staccata
Grazie per la disponibilità
La gemma sul ramo è già spuntata
Il ferro da stiro non scalda
Ho una fame da lupo
La volpe è passata di nuovo nel cortile
La colonna del parcheggio è rigata
Il bosco dietro casa è pieno di zecche
La valle è sotto la nebbia
I calzini neri sono finiti
Il castello di sabbia costa otto euro nel kit
Il pane senza glutine arriva il martedì?
La guerra dei prezzi non ci interessa
Sbatto la testa contro il muro con questo modulo
La mazza da baseball è nel reparto sport
La farina 00 è esaurita
Il barone rampante è il libro della terza media
La corsa del bus è saltata
Viale alberato o no, il parcheggio non si trova
Il largo delle spalle è 44
La contrada ha vinto il palio
Il corso serale costa 90 euro
A gennaio scade il tesserino
Settembre per noi è impossibile
L'Epifania siete chiusi?
La festa della Repubblica cade di martedì
Per Hanukkah faccio un ordine grande
Il morbo di Alzheimer di mio nonno peggiora
Ho la tiroidite di Hashimoto
La celiachia va certificata
Il test per la mononucleosi è negativo
La pressione è 140 su 90
L'infermiera del piano è stata gentile
Il ragioniere ha chiuso il bilancio
Assumono un addetto paghe
Il direttore di filiale riceve su appuntamento
Il portinaio va in pensione a giugno
La Coop ha finito l'offerta
Ho il Folletto rotto
La stampante Epson non si collega
Il Dyson aspira poco
Volevo un piumino Moncler taglia M
Il Bimby dà errore 31
La Punto consuma troppo
PowerPoint non apre il file
Su Zoom mi buttano fuori
La PEC risulta piena
L'app di Poste non manda il codice
Gli Oro Saiwa sono in promozione
Ho speso 45,90 in tutto
Il conguaglio è di 212 euro
Sono 3 rate da 150
L'interesse è al 3,2 per cento
La classe energetica è B
Il contratto dura 24 mesi
La taglia 46 veste stretta
Il volo parte alle 6.40
La cifra in busta è inferiore di 80 euro
Il POS non stampa
La marca da bollo da 16 euro serve?
Il Black Friday vale anche online?
L'Avvento inizia domenica, avete i calendari?
La Vigilia consegnate fino alle 13?
"""),
    "plain": lines("""
Salve, siete aperti domenica?
La consegna è in ritardo di tre giorni
Mi mandate il catalogo aggiornato?
Vi ringrazio per la pazienza
Il colore non è quello ordinato
Non mi è arrivata la mail di conferma
Posso anticipare la visita?
Il sito mi dà pagina bianca
Ho dimenticato il codice utente
I termosifoni restano freddi
Va benissimo così
Perdonate l'orario
Quanto tempo ci vuole per il rimborso?
Ho un forte mal di schiena
Voglio chiudere il conto
L'addebito è partito due volte
Richiamatemi quando potete
Lo sportello automatico non dà contanti
C'è disponibilità per venerdì sera?
Vi giro lo screenshot
La garanzia copre anche lo schermo?
Devo portare i documenti originali?
Il garage è allagato
La tariffa è cambiata senza avviso
Domani faccio il turno di mattina
Stornate l'importo per favore
Il farmaco è da ordinare?
La confezione era già aperta
Quando accreditano lo stipendio?
Lasciate stare, ci ho pensato io
Si può pagare in contanti?
Il wifi non va in camera
Mancano le viti per montarlo
Serve la prescrizione?
La luce delle scale resta sempre accesa
Fate orario continuato?
Mi serve la dichiarazione per il datore di lavoro
Ho chiuso la pratica online
Aspetto notizie
Perfetto, grazie di tutto
"""),
    "city": lines("""
Avete un punto vendita a Roma?
Parto per Napoli sabato mattina
Da Genova si può ritirare in giornata?
La sede di Modena è chiusa
Sto rientrando da Trieste
A Perugia c'è sciopero dei mezzi
Il fornitore di Udine non risponde
Quanto costa spedire a Palermo?
Il collega di Ancona arriva lunedì
Ci sono tecnici in zona Pescara?
"""),
}}
