"""Invented German material. "|" separates names; one sentence per line."""


def lines(s):
    return [x.strip() for x in s.strip().split("\n")]


M = {"choose": {
    "common": "Anna|Thomas|Julia|Michael|Laura|Stefan|Katharina|Andreas|Lisa|Christian|Sarah|Markus|Lena|Tobias|Johanna|Florian|Sabine|Daniel|Nicole|Sebastian|Melanie|Alexander|Christina|Jan|Miriam",
    "word": "Ernst|Wolf|Rose|Heide|Sonja|Linde|Mark|Erika|Kai|Freya",
    "foreign": "Mehmet|Ayşe|Murat|Elif|Piotr|Katarzyna|Ahmad|Layla|Andrei|Oleksandr|Giuseppe|Dragana|Nikolaos|Thi Mai|Farid",
    "short": "Tom|Steffi|Basti|Kathi|Flo|Michi|Andi|Jule|Alex|Tobi",
    "s_common": "Müller|Schmidt|Schneider|Meyer|Weber|Schulz|Wagner|Hoffmann|Schäfer|Bauer|Richter|Neumann|Schwarz|Zimmermann|Braun|Krüger|Hofmann|Hartmann|Lange|Schmitt|Werner|Krause|Meier|Lehmann|Schmid|Schulze|Maier|Köhler|Herrmann|Walter",
    "s_word": "Klein|Koch|Becker|Fischer|Wolff|Vogel|Berg|Sommer|Jung|König",
    "s_foreign": "Yılmaz|Kaya|Nowak|Haddad|Popescu|Kovalenko|Russo|Petrović|Nguyen|Hosseini",
    "s_particle": "von Berg|zu Hohenfeld|Meyer-Lindner|van den Broek|von der Heyde",
    "famous": "Thomas Müller|Michael Wagner|Stefan Raab|Sebastian Koch|Thomas Schmidt|Daniel Richter|Julia Jentsch|Lena Meyer|Christian Lindner|Alexander Klein|Katharina Thalbach|Andreas Gabalier|Sebastian Vogel|Jan Becker|Michael Schulz|Christina Stürmer|Sarah Connor|Markus Lanz|Florian Silbereisen|Tobias Moretti|Anna Fischer|Michael Ballack|Sabine Heinrich|Lisa Fitz|Laura Müller|Johanna Wolff|Michael Koch|Christian Wolff|Alexander Herrmann|Stefan Zweig|Lisa Müller|Markus Schmid|Daniel Craig|Tom Schilling",
    "regions": [{
        "streets": "Lindenstraße|Hauptstraße|Bahnhofstraße|Gartenweg|Schulstraße|Am Marktplatz|Rosenweg|Goethestraße|Schillerstraße|Kirchgasse|Waldweg|Berliner Allee|Mühlenstraße|Bergstraße|Am Stadtpark|Birkenweg|Ringstraße|Friedrich-Ebert-Straße|Kastanienallee|Brunnengasse|Industriestraße|Ahornring|Wiesengrund|Mozartstraße|Uferpromenade|Jahnplatz|Erlenweg|Karl-Marx-Straße|Dorfstraße|An der Alten Mühle",
        "cities": "Köln:506##|Leipzig:041##|Dresden:010##|Hannover:301##|Nürnberg:904##|Bremen:281##|Münster:481##|Freiburg:791##|Augsburg:861##|Kiel:241##|Erfurt:990##|Rostock:180##|Kassel:341##|Ulm:890##|Bad Homburg:613##|Gütersloh:333##|Pirna:017##|Lüneburg:213##|Weimar:994##|Fürth:907##",
        "numbers": "{n}|{n}|{n}|{n}|{n}a|{n} b|{n}-{n}",
        "layouts": "{s} {n}, {z} {c}|{s} {n}, {z} {c}|{s} {n} in {z} {c}|{s} {n}, {c}|{s} {n}|{s} {n} {z} {c}|{s} {n}, {z}|{s}, {c}",
        "abbrev": "straße=str.|Straße=Str.",
    }],
    "person": lines("""
hallo, hier ist {P}, ich wollte nach meiner Bestellung fragen
Guten Morgen, mein Name ist {P} und ich hätte gern einen Termin
ich habe es gestern an {G} geschickt
{G} meinte, ich soll euch hier schreiben
sorry für die Verspätung, hier ist {G}
die Reservierung läuft auf {P}
können Sie das Paket auf {P} eintragen?
sind die Befunde für {P} schon da?
Dr. {S}, ich schreibe wegen meines Rezepts
guten Abend Frau {S}, die Kleine hat immer noch Fieber
ich hab heute früh mit Herrn {S} gesprochen, er sagte ich soll warten
{G} schafft es nicht um 15 Uhr, geht auch später?
morgen holt {G} das ab
Tisch für {G} und {G} am Samstagabend
ich schreibe für Frau {S}, sie hört am Telefon schlecht
Guten Tag, {S} aus dem dritten Stock
Familie {S} lässt ständig die Haustür offen
{P} hat das Hausgeld bezahlt, bitte prüfen
anbei die Krankmeldung von {P}
ich beantrage Urlaub vom 3. bis 10. Gruß {P}
hi {G}, kannst du meine Schicht am Donnerstag übernehmen?
{G}, ruf mich an wenn du kurz Zeit hast
vielen Dank {G}!
ich wollte mich bei {G} für die nette Beratung bedanken
die Überweisung kam von {P}
Kontoinhaber ist {P}
in meiner Familie hat auch {G} die Kundenkarte
das Auto holt {G} für mich ab
Name: {P}
Patient: {P}
Reisekostenabrechnung von {P}, fehlt da noch was?
mit wem schreibe ich? vorhin war es {G}
Sie haben mich zu Frau {S} durchgestellt, dann war die Leitung weg
der Techniker, Herr {S}, sollte um 9 kommen
{S} hier, Wohnung 4, die Heizung ist schon wieder aus
bei den Stunden von {P} ist ein Fehler
{P} hat keine Gehaltsabrechnung bekommen
ich bin für {G} an der Kasse eingesprungen, bitte Stunden notieren
ist {G} da?
ich bin's nochmal, {G}
der Hund von {G} bellt die ganze Nacht
die Vollmacht ist von {P} für {P} unterschrieben
heute bringe ich {G} zur Untersuchung
{G} hat gestern zweimal angerufen, keiner ging ran
hallo, ich melde mich im Auftrag von {P}
{S} sagt die Physio ab
der kaputte Topf gehört {S}, nicht mir
könnt ihr {G} noch zur Weihnachtsfeier anmelden?
wann hat {G} heute Feierabend?
falls du {G} siehst, ich hab die Schlüssel
die Karte läuft auf {P} und geht nicht
Quittung bitte auf {P}
zwei Mitgliedschaften, eine für {P} und eine für {G}
sagt {G} Bescheid, das Sofa kommt Donnerstag
ok dann frag ich {G}
hiermit kündige ich, {P}, meinen Vertrag
schicken Sie das Angebot bitte an Herrn {S}
hat Dr. {S} freitags Sprechstunde?
bis morgen, {G}
{G}? {G}? antwortet bitte
bei uns zu Hause ist noch {G}, sechs Jahre alt
in der Klasse ist auch noch {G}
der Bote hat es bei einem {S} abgegeben
ich möchte das Konto von {P} auflösen
der Scheck ist von {P}
{P}
gebt {G} Bescheid, das Meeting fällt aus
es geht um {P}, seit letzter Woche im Krankenhaus
ist Herr {S} samstags da?
ist für {G} ein Platz frei geworden?
"""),
    "address": lines("""
ich wohne {A}
meine Adresse ist {A}
bitte schicken an {A}, danke
die Lieferung geht an {A}
wir sind umgezogen, neue Anschrift {A}
Rechnungsadresse: {A}
Wasserschaden, {A}
kann morgen jemand vorbeikommen? {A}
{A}
hier die neue Adresse: {A}, bitte ändern
laut Sendungsverfolgung zugestellt, aber bei {A} ist nichts angekommen
ich bin {P}, wohnhaft {A}
Lieferung an {P}, {A}
auf der Klingel steht {S}, {A}
Frau {S} ist umgezogen: {A}
Abholung ab 18 Uhr möglich, {A}
der Aufzug ist schon wieder kaputt, {A}
gemeldet bin ich {A}, wohne aber gerade woanders
kann der Installateur zwischen 9 und 12 kommen? {A}
die neue Karte bitte an {A} senden
mein Büro ist {A}
ich möchte meine Anschrift ändern: {A}
ein Lieferwagen blockiert die Einfahrt, {A}
Bestellung Nr. 3 geht an {A}
{G} braucht einen Hausbesuch, {A}
meine Hausarztpraxis ist in der Nähe, {A}
die Therme zur Wartung steht hier: {A}
Entschuldigung, richtig ist {A}, nicht die alte
wir treffen uns vor dem Haus, {A}
bitte zweimal klingeln, {A}
ein Bußgeldbescheid kam an {A}, da wohne ich nicht mehr
für die Rechnung bitte {A} verwenden
Unterlagen an {P}, {A}
Sperrmüllabholung ist bestellt für {A}
Hausgemeinschaft {A}: Licht im Treppenhaus B defekt
zur Immobilie für den Kredit: {A}
können Sie mir Kontoauszüge per Post schicken? {A}
Taxi um 6 Uhr ab {A} bitte
Blumen bis Mittag an {A}
der Hausmeister ist nur vormittags da, {A}
"""),
    "trap": lines("""
Das ist mein voller Ernst
Im Wald wurde ein Wolf gesichtet
Die Rose im Topf ist vertrocknet
Die Heide blüht gerade so schön
Die Linde vor dem Haus muss geschnitten werden
Wie viel Mark war das früher?
Die Küche ist viel zu klein
Der Koch hat heute frei
Beim Bäcker gibt es keine Brezeln mehr
Der Fischer verkauft freitags am Hafen
Ein Vogel sitzt im Lüftungsschacht
Über den Berg sind wir noch nicht
Im Sommer sind wir verreist
Das Angebot gilt für Jung und Alt
Der Müller liefert das Mehl erst morgen
Die Straße ist bis Mittag gesperrt
Am Platz vor dem Rathaus ist Markt
Der Weg zum Lager ist vereist
Die Allee wird gerade neu gepflanzt
Im April läuft der Mietvertrag aus
Der Mai ist voller Feiertage
Haben Sie an Ostern offen?
Liefert ihr an Heiligabend?
Der Ramadan beginnt dieses Jahr früher
An Fronleichnam haben wir zu
Zu Pfingsten sind wir weg
Ich habe Morbus Crohn, bitte ohne Gluten
Gibt es eine Sprechstunde für Parkinson?
Mein Asthma ist schlimmer geworden
Diabetes Typ 2 liegt in der Familie
Kann ich die Impfung gegen Gürtelrose buchen?
Der Hausmeister geht im Juni in Rente
Die Verwaltung muss die Versammlung einberufen
Die Personalabteilung ist im Urlaub
Wir suchen eine Aushilfe an der Kasse
Der neue Filialleiter fängt Montag an
Mein Thermomix zeigt einen Fehler
Der Kindle lädt nicht mehr
Excel stürzt beim Speichern ab
Das habe ich bei Aldi gekauft
Der Miele Staubsauger macht Geräusche
Teams hat wieder keinen Ton
Beim Golf leuchtet die Motorlampe
Die Fritzbox startet ständig neu
Das Nutella Glas kam zerbrochen an
Insgesamt 1.250 Euro in drei Raten
Bei der Erstattung fehlen 12,50
Ich habe schon 300 Euro angezahlt
Das Hausgeld ist um 4 Prozent gestiegen
Der Türcode geht nicht
Vorgang 48 ist immer noch offen
Online ist es 30 Euro billiger
Zweimal Margherita zum Mitnehmen
Der Bürgermeister eröffnet die Bücherei
Der Briefkasten wurde aufgebrochen
Ich habe kein Kleingeld
Die Apotheke macht Mittagspause
Die gelbe Tonne wurde nicht geleert
Der Kaiserschmarrn war kalt
Die Wolle ist aufgebraucht
Das Kai-Messer aus Japan ist ausverkauft
Die Erika im Balkonkasten ist erfroren
Das Katzenfutter Sorte Huhn fehlt
Die Bank am Eingang ist kaputt
Der Schreiner kommt nicht
Die Wolfsmilch im Garten ist giftig
Ein Rosenkohl Auflauf zum Mitnehmen
Die Marke ist mir egal
Der Lindenblütentee ist ausverkauft
Ernsthaft, schon wieder Stau
"""),
    "plain": lines("""
Guten Morgen, wann machen Sie auf?
Mein Paket ist noch nicht da
Können Sie mir ein Angebot schicken?
Vielen Dank, sehr freundlich
Falsche Größe bestellt, kann ich umtauschen?
Die Rechnung lässt sich nicht öffnen
Ich brauche dringend einen Termin
Ich kann mich nicht anmelden
Mein Passwort ist abgelaufen
Die Heizung geht seit heute früh nicht
Ok super, bis dann
Sorry für die Störung am Sonntag
Was kostet der Expressversand?
Ich habe 38,5 Fieber
Ich möchte mein Abo kündigen
Meine Zahlung wurde abgelehnt
Können Sie nach 17 Uhr zurückrufen?
Der Automat hat meine Karte eingezogen
Ist Samstag noch was frei?
Anbei ein Foto vom Schaden
Ich habe den Kassenbon verloren
Muss das Formular im Original unterschrieben werden?
Das Wasser im Keller ist wieder gestiegen
Ich verstehe diesen Posten auf der Abrechnung nicht
Ist die Nachtschicht bestätigt?
Bitte die doppelte Abbuchung zurückbuchen
Ist mein Rezept fertig?
Der Artikel kam kaputt an
Wann beginnt der Schlussverkauf?
Hat sich erledigt, danke
Kann ich bei Lieferung zahlen?
Die Verbindung bricht alle fünf Minuten ab
Im Karton fehlt ein Teil
Brauche ich einen Ausweis?
Das Tor steht seit gestern offen
Haben Sie über Mittag geöffnet?
Ich brauche eine Krankschreibung
Ich finde die Bestellbestätigung nicht
Geben Sie mir heute noch Bescheid?
Alles gut, danke
"""),
    "city": lines("""
Liefert ihr auch nach Köln?
Morgen bin ich beruflich in Leipzig
Hat der Laden in Dresden noch offen?
Wie lange braucht der Versand aus Hannover?
Gibt es eine Werkstatt in Nürnberg?
Der Zug nach Bremen hat Verspätung
In Freiburg schneit es
Ich komme Donnerstag aus Kiel zurück
Die Filiale in Ulm geht nicht ran
Nächsten Monat ziehe ich nach Erfurt
"""),
}, "measure": {
    "common": "Claudia|Peter|Sandra|Martin|Kathrin|Frank|Stefanie|Matthias|Nadine|Oliver|Franziska|Dennis|Vanessa|Patrick|Carina|Benjamin|Annika|Philipp|Jessica|Marcel|Kerstin|Simon|Theresa|Lukas|Hannah",
    "word": "Fritz|Horst|Jasmin|Viktoria|Felix|Hertha|Merle|Ruth|Marina|Falk",
    "foreign": "Emre|Zeynep|Hakan|Fatma|Krzysztof|Agnieszka|Yusuf|Noor|Ioana|Iryna|Salvatore|Jelena|Dimitrios|Van Minh|Parisa",
    "short": "Matze|Steffen|Susi|Uli|Vroni|Kalle|Lexi|Nils|Mona|Phil",
    "s_common": "Kaiser|Fuchs|Peters|Lang|Scholz|Möller|Weiß|Hahn|Keller|Friedrich|Günther|Frank|Berger|Winkler|Roth|Beck|Lorenz|Baumann|Franke|Albrecht|Schuster|Simon|Ludwig|Böhm|Winter|Kraus|Schumacher|Krämer|Vogt|Stein",
    "s_word": "Jäger|Schreiber|Ziegler|Sauer|Kurz|Busch|Horn|Seidel|Engel|Pohl",
    "s_foreign": "Demir|Şahin|Wiśniewski|Khalil|Ionescu|Shevchenko|Esposito|Jovanović|Tran|Karimi",
    "s_particle": "von Hagen|vom Feld|Schulz-Brandt|de Vries|von und zu Aichberg",
    "famous": "Fritz Lang|Michelle Hunziker|Martin Winter|Peter Lustig|Frank Zander|Matthias Schweighöfer|Claudia Roth|Martin Suter|Oliver Kahn|Peter Maffay|Philipp Lahm|Benjamin Blümchen|Dennis Schröder|Simon Rolfes|Franziska Weisz|Patrick Lindner|Lukas Podolski|Martin Semmelrogge|Peter Kraus|Frank Schätzing|Hannah Arendt|Vanessa Mai|Claudia Schiffer|Oliver Pocher|Sandra Maischberger|Nadine Angerer|Carina Witthöft|Annika Beck|Patrick Vogt|Peter Scholl|Frank Elstner|Matthias Sammer|Martin Schulz|Simon Stein",
    "regions": [{
        "streets": "Buchenstraße|Königsallee|Poststraße|Feldweg|Kirchstraße|Am Rathausplatz|Tulpenweg|Lessingstraße|Heinestraße|Töpfergasse|Forstweg|Hamburger Chaussee|Weidenstraße|Talstraße|Am Sportplatz|Fichtenweg|Südring|Konrad-Adenauer-Straße|Platanenallee|Gerbergasse|Gewerbestraße|Eichendorffring|Sonnenhang|Beethovenstraße|Neckarufer|Theaterplatz|Holunderweg|Rudolf-Breitscheid-Straße|Lange Reihe|Unter den Weiden",
        "cities": "Berlin:10###|Hamburg:20###|München:80###|Frankfurt am Main:60###|Stuttgart:70###|Düsseldorf:40###|Dortmund:44###|Essen:45###|Mannheim:68###|Karlsruhe:76###|Wiesbaden:65###|Bielefeld:336##|Halle (Saale):061##|Magdeburg:391##|Saarbrücken:661##|Regensburg:930##|Flensburg:249##|Castrop-Rauxel:445##|Passau:940##|Celle:292##",
        "numbers": "{n}|{n}|{n}|{n}|{n}c|{n}/1|{n} a",
        "layouts": "{s} {n}, {z} {c}|{s} {n}, {z} {c}|{s} {n} in {z} {c}|{s} {n}, {c}|{s} {n}|{s} {n} {z} {c}|{s} {n}, {z}|{s}, {c}",
        "abbrev": "straße=str.|Straße=Str.",
    }],
    "person": lines("""
hallo, {P} am Apparat, ich habe eine Frage zur letzten Rechnung
kurz zu mir: {P}, neu eingezogen im zweiten Stock
hat {G} euch die Fotos schon geschickt?
ich habs am Freitag {G} gegeben
hier {G}, ich komme telefonisch nicht durch
Termin um 10 auf den Namen {S}
ich möchte auf den Namen {P} reservieren
ist das Blutbild für {P} fertig?
Sehr geehrter Herr Dr. {S}, anbei meine Werte
Herr Doktor, es geht um {G}, der Husten ging die ganze Nacht
Herr {S} hatte mir die Aufstellung versprochen
{G} geht heute nicht zur Schule, wir brauchen eine Entschuldigung
ich komme anstelle von {G}
{G} und {G} machen beide den Kurs
ich wohne mit Herrn {S} zusammen
liebe Hausverwaltung, hier Familie {S}, wieder Feuchtigkeit im Bad
die {S} von oben haben die Räder im Flur abgestellt
haben Sie die Zahlung von {P} verbucht?
ich leite Ihnen den Ausweis von {P} weiter
ich bitte um einen freien Donnerstagnachmittag. {P}
hey {G} springst du Sonntag ein?
{G} sorry, bin in zehn Minuten da
alles Gute zum Geburtstag {G}
großes Lob an {G} an der Fleischtheke
die Steuer hat {P} überwiesen
der Kredit läuft auf {P} und {P}
aus meiner Familie ist {G} schon Kunde bei euch
zum Handy abholen kommt {G} vorbei
Vor- und Nachname: {P}
Mitglied: {P}
wie ist der Stand beim Antrag von {P}?
letztes Mal hat mich {G} betreut
können Sie mich mit Frau {S} verbinden?
der Klempner, ein Herr {S}, ist nicht erschienen
{S}, Hausnummer 2, das Licht im Flur ist durchgebrannt
auf dem Stundenzettel von {P} fehlt der Samstag
der Chip von {P} öffnet die Tür nicht
ich habe die Schicht von {G} gemacht, bitte ans Büro weitergeben
habt ihr {G} bei euch?
da bin ich wieder, {G}
das Rad von {G} steht immer noch im Eingang
ich, {P}, bevollmächtige {P} zur Abholung
um 17 Uhr fahre ich {G} zum Kinderarzt
{G} hat gestern am Telefon alles erklärt
ich schreibe für {P}, ohne WhatsApp
{S} muss die Zahnreinigung absagen
das Einschreiben war für {S}
setzt {G} bitte auf die Essensliste
wie lange ist {G} noch im Laden?
wenn {G} vorbeikommt, gebt bitte den Umschlag mit
die Versicherung läuft auf {P}, ich zahle aber
Rechnung an {P} bitte
zwei Anmeldungen: {P} und {G}
kann jemand {G} sagen, dass die Brille da ist?
gut, ich kläre das mit {G} und melde mich
{P} bittet um eine Kopie des Mietvertrags
Kostenvoranschlag an Herrn {S} richten
bietet Professorin {S} auch Online-Termine an?
mit freundlichen Grüßen {P}
{G}!! der Ofen raucht
wir haben auch noch {G}, zwei Jahre alt
normalerweise fährt mich {G} zum Sport
der Fahrer hat nach einem {S} gefragt
bitte das Konto von {P} wegen eines Todesfalls schließen
ausgefüllt von {P}
{P} anwesend
richtet {G} aus, nicht zu warten
aus gesundheitlichen Gründen schafft es {P} nicht an den Schalter
ist Bauleiter {S} heute auf der Baustelle?
noch ein Platz für {G} im Ferienprogramm?
"""),
    "address": lines("""
bin {A}
Lieferanschrift: {A}
einfach an {A} schicken
der Einkauf muss zu {A}, dritter Stock
seit Montag neue Wohnung: {A}
Wohnort: {A}
es riecht nach Gas, {A}
wann könnt ihr kommen? {A}
Adresse {A}
bitte Stammdaten ändern auf {A}
der Paketbote findet die Klingel nicht, {A}
ich heiße {P} und lebe {A}
zu Händen {P} - {A}
an der Tür steht {S}, {A}
Familie {S} ({A}) möchte die Abrechnung sehen
den Schlüssel lege ich beim Nachbarn ab, {A}
die Haustür schließt nicht mehr, {A}
für die Kontrolle zuhause: {A}
brauche dringend einen Elektriker, {A}
kommt die neue EC-Karte an {A}?
ich arbeite {A} und kann mittags abholen
neue Anschrift: {A}
vor {A} liegen Müllsäcke auf dem Gehweg
holt ihr die Retoure ab? {A}
{G} wartet auf den Pflegedienst, {A}
ist die Notdienstapotheke wirklich {A}?
Dach undicht im Haus {A}
Achtung, richtige Hausnummer: {A}
hol mich bitte ab, {A}
beim Pförtner abgeben, {A}
im Strafzettel steht {A}, das stimmt nicht
Daten für die Quittung: {P}, {A}
Einschreiben an {P} c/o {S}, {A}
Küchenaufbau bei {A}, richtig?
Eigentümerversammlung um 19 Uhr, {A}
das zu versichernde Haus: {A}
das Scheckheft bitte an {A}
Krankentransport um 8 ab {A}
Torte bis 16 Uhr zu {A}
seit zwei Stunden kein Wasser, {A}
"""),
    "trap": lines("""
Die Fritz Kola ist leer
Der Horst im Baum gehört einem Storch
Der Jasmin duftet bis ins Büro
Die Hertha hat schon wieder verloren
Merle heißt bei uns die Amsel
Die Marina ist im Winter geschlossen
Der Falke kreist über dem Parkplatz
Ich bin sauer wegen der Gebühr
Fassen Sie sich bitte kurz
Der Busch vor dem Fenster muss weg
Das Horn am Fahrrad fehlt
Der Engel auf dem Baum ist zerbrochen
Der Jäger hat das Reh gemeldet
Der Ziegel auf dem Dach ist locker
Ein Fuchs war wieder an den Tonnen
Kaiserwetter heute, der Biergarten ist voll
Der Keller steht unter Wasser
Ein Stein hat die Scheibe getroffen
Der Winter kommt früh
Das Brot ist weiß und weich
Der Hahn in der Küche tropft
Die Gasse ist schlecht beleuchtet
Der Ring am Stadtrand ist dicht
Der Kurs startet im Januar
Im September passt es uns besser
Macht ihr im August Betriebsferien?
Am Tag der Deutschen Einheit offen?
Habt ihr Dreikönigskuchen?
Zum Zuckerfest brauche ich eine große Bestellung
Die Fastenzeit läuft, also keine Schokolade
Gilt der Black Friday auch online?
Meine Oma hat Alzheimer
Ich habe Hashimoto
Der Zöliakie Test war positiv
Ist Pfeiffersches Drüsenfieber noch ansteckend?
Mein Blutdruck ist 140 zu 90
Die Arzthelferin war sehr nett
Der Buchhalter hat den Abschluss fertig
Gesucht wird ein Lohnbuchhalter
Der Direktor empfängt nur mit Termin
Die Bäckerin geht im Sommer in Rente
Rewe hat den falschen Ersatz geliefert
Mein Vorwerk Sauger zieht nicht mehr
Der Epson Drucker verbindet sich nicht
Die Bosch Spülmaschine zeigt E15
Ich wollte die Jacke von Jack Wolfskin in M
Der Corsa schluckt viel Sprit
PowerPoint öffnet die Datei nicht
Zoom wirft mich ständig raus
Mein Postfach ist voll
Die Sparkassen App sendet keinen Code
Die Leibniz Kekse sind im Angebot
Das macht zusammen 45,90
Die Nachzahlung beträgt 212 Euro
Das sind 3 Raten zu 150
Der Zins liegt bei 3,2 Prozent
Energieklasse B
Der Vertrag läuft 24 Monate
Größe 38 fällt klein aus
Der Flug geht um 6.40
Beim Lohn fehlen 80 Euro
Das Kartengerät druckt nicht
Braucht man eine Gebührenmarke?
Die Adventskalender sind schon da?
Zu Silvester bitte Berliner vorbestellen
Die Kirchensteuer wurde abgezogen
Die Marina Sitzplätze sind ausgebucht
Die Lange Nacht der Museen ist ausverkauft
Der Sportplatz bleibt gesperrt
Der Schlosser kommt in einer Stunde
"""),
    "plain": lines("""
Hallo, habt ihr sonntags geöffnet?
Die Lieferung ist drei Tage zu spät
Kann ich den neuen Katalog bekommen?
Danke für Ihre Geduld
Das ist nicht die bestellte Farbe
Die Bestätigungsmail kam nie an
Kann ich den Termin vorziehen?
Die Seite bleibt weiß
Ich habe meinen Benutzernamen vergessen
Die Heizkörper bleiben kalt
Passt wunderbar
Entschuldigt die Uhrzeit
Wie lange dauert die Erstattung?
Ich habe starke Rückenschmerzen
Ich will mein Konto schließen
Mir wurde zweimal abgebucht
Bitte rufen Sie zurück, sobald es geht
Der Geldautomat gibt nichts aus
Ist Freitagabend noch was frei?
Ich schicke einen Screenshot
Deckt die Garantie das Display ab?
Soll ich die Originale mitbringen?
Die Garage ist vollgelaufen
Der Tarif wurde ohne Ankündigung geändert
Morgen habe ich Frühschicht
Bitte den Betrag stornieren
Muss das Medikament bestellt werden?
Die Packung war schon offen
Wann kommt das Gehalt?
Schon gut, ich habs gemacht
Nehmt ihr Bargeld?
Im Schlafzimmer kein WLAN
Die Schrauben liegen nicht bei
Brauche ich dafür ein Rezept?
Das Flurlicht bleibt die ganze Nacht an
Habt ihr durchgehend auf?
Ich brauche eine Bescheinigung für den Arbeitgeber
Ich habe den Vorgang online geschlossen
Ich warte auf Rückmeldung
Perfekt, danke für alles
"""),
    "city": lines("""
Habt ihr eine Filiale in Berlin?
Samstag früh fahre ich nach Hamburg
Kann man in München am selben Tag abholen?
Das Büro in Essen ist zu
Bin gerade auf dem Rückweg aus Stuttgart
In Dortmund streiken heute die Busse
Der Lieferant aus Mannheim meldet sich nicht
Was kostet der Versand nach Passau?
Die Kollegin aus Celle kommt Montag
Sind Techniker rund um Regensburg unterwegs?
"""),
}}
