"""Invented French material. "|" separates names; one sentence per line.
No name slot follows a word that elides (de, que, le)."""


def lines(s):
    return [x.strip() for x in s.strip().split("\n")]


M = {"choose": {
    "common": "Camille|Julien|Léa|Nicolas|Manon|Thomas|Chloé|Maxime|Sarah|Antoine|Julie|Romain|Émilie|Mathieu|Laura|Alexandre|Pauline|Guillaume|Marine|Sébastien|Céline|Quentin|Audrey|Florian|Mélanie",
    "word": "Pierre|Rose|Olive|Aimé|Prune|Clément|Constance|Marin|Colombe|Parfait",
    "foreign": "Mohamed|Fatima|Youssef|Amina|Mamadou|Aïssatou|João|Fernanda|Mehmet|Elif|Andrei|Linh|Priyanka|Giulia|Wei",
    "short": "Max|Juju|Nico|Manu|Alex|Seb|Mel|Flo|Caro|Toto",
    "s_common": "Martin|Bernard|Dubois|Thomas|Robert|Richard|Durand|Leroy|Moreau|Simon|Laurent|Lefebvre|Michel|Garcia|David|Bertrand|Roux|Vincent|Fournier|Morel|Girard|André|Lefèvre|Mercier|Dupont|Lambert|Bonnet|François|Martinez|Legrand",
    "s_word": "Petit|Blanc|Boulanger|Fontaine|Rivière|Chevalier|Marchand|Berger|Masson|Roche",
    "s_foreign": "Benali|Diallo|Traoré|Da Silva|Yilmaz|Nguyen|Pereira|El Idrissi|Ouédraogo|Rossi",
    "s_particle": "de la Tour|Le Goff|de Carvalho|Saint-Martin|Le Gall",
    "famous": "Antoine Dupont|Sébastien Chevalier|Nicolas Sarkozy|Thomas Pesquet|Julien Doré|Camille Claudel|Laura Smet|Léa Seydoux|Manu Chao|Romain Duris|Mélanie Laurent|Émilie Simon|Sarah Bernhardt|Nicolas Bedos|Alexandre Dumas|Michel Laurent|Simon Martin|Guillaume Canet|Maxime Le Forestier|Julie Gayet|Florian Rousseau|Pauline Ferrand|Thomas Legrand|Nicolas Canteloup|Antoine Griezmann|Camille Lacourt|Marine Le Pen|Mathieu Valbuena",
    "regions": [{
        "streets": "rue des Lilas|rue Victor Hugo|avenue Jean Jaurès|boulevard Voltaire|place de la Mairie|chemin des Vignes|allée des Tilleuls|impasse du Moulin|rue de la Gare|avenue de la République|cours Gambetta|quai de la Fosse|rue Pasteur|route de Lyon|rue des Écoles|place du Marché|rue Saint-Michel|boulevard de Strasbourg|chemin du Pré Vert|allée des Acacias|rue Molière|avenue Foch|square des Peupliers|rue du Faubourg Saint-Antoine|impasse des Cerisiers|rue Jules Ferry|passage Saint-Roch|rue de Verdun|lotissement Les Genêts|rue du 8 Mai 1945",
        "cities": "Lyon:6900#|Toulouse:31#00|Nantes:44#00|Strasbourg:67#00|Lille:59#00|Rennes:35#00|Grenoble:38#00|Dijon:21000|Angers:49#00|Nîmes:30#00|Villeurbanne:69100|Saint-Étienne:42#00|Le Mans:72#00|Brive-la-Gaillarde:19100|Annecy:74000|Pau:64000|Quimper:29000|Niort:79000|Vannes:56000|Montreuil:93100",
        "numbers": "{n}|{n}|{n}|{n}|{n} bis|{n} ter|n°{n}",
        "layouts": "{n} {s}, {z} {c}|{n} {s}, {z} {c}|{n} {s} {z} {c}|{n} {s}, {c}|{n} {s}|{n}, {s} - {z} {c}|{n} {s}, {z}|{s}, {c}",
        "abbrev": "avenue=av.|boulevard=bd|chemin=ch.|impasse=imp.|place=pl.",
    }],
    "person": lines("""
bonjour, c'est {P}, je voulais savoir où en est ma commande
Bonjour, je m'appelle {P} et je voudrais prendre rendez-vous
j'ai tout envoyé à {G} hier
{G} m'a dit de vous écrire ici
désolé pour le retard, c'est {G}
la réservation est au nom suivant : {P}
vous pouvez mettre le colis au nom {P} ?
les résultats pour {P} sont arrivés ?
Docteur {S}, je vous écris pour mon ordonnance
bonsoir Madame {S}, la petite a encore de la fièvre
j'ai eu M. {S} ce matin, il m'a dit d'attendre
{G} ne peut pas venir à 15h, on peut décaler ?
{G} passera chercher demain
une table pour {G} et {G} samedi soir
je vous écris pour Mme {S}, elle entend mal au téléphone
bonjour, ici {S}, troisième étage
la famille {S} laisse toujours la porte ouverte
{P} a réglé les charges, pouvez-vous vérifier ?
ci-joint l'arrêt de travail pour {P}
je demande un congé du 3 au 10. Merci, {P}
salut {G}, tu peux prendre mon service jeudi ?
{G}, rappelle-moi quand tu as deux minutes
merci beaucoup {G} !
je voulais remercier {G} pour l'accueil au magasin
le virement vient du compte : {P}
titulaire du compte : {P}
dans ma famille, {G} a la même carte de fidélité
la voiture, c'est {G} qui vient la récupérer
Nom et prénom : {P}
patient : {P}
note de frais pour {P}, il manque quelque chose ?
je parle à qui ? tout à l'heure c'était {G}
vous m'avez passé Mme {S} mais ça a coupé
le technicien, M. {S}, devait venir à 9h
ici {S}, appartement 4, la chaudière est encore en panne
il y a une erreur dans les heures pour {P}
{P} n'a pas reçu son bulletin de paie
j'ai remplacé {G} en caisse, notez mes heures
{G} est là ?
c'est encore moi, {G}
le chien chez {G} aboie toute la nuit
la procuration est signée par {P} pour {P}
j'accompagne {G} à la consultation aujourd'hui
{G} a appelé deux fois hier sans réponse
bonjour, j'appelle pour {P}
{S} annule la séance de kiné
le pot cassé appartient à Mme {S}, pas à moi
vous pouvez inscrire {G} au repas de Noël ?
{G} finit à quelle heure aujourd'hui ?
si tu vois {G}, dis-lui que j'ai les clés
la carte est au nom {P} et elle ne passe pas
reçu à établir pour {P} svp
deux adhésions, une pour {P} et une pour {G}
prévenez {G}, le canapé arrive jeudi
ok je demande à {G}
je soussigné {P} souhaite résilier mon contrat
envoyez le devis à M. {S}
le Dr {S} consulte le vendredi ?
à demain, {G}
{G} ? {G} ? répondez svp
à la maison nous avons aussi {G}, six ans
il y a aussi {G} dans sa classe
le livreur l'a laissé à un certain {S}
je veux clôturer le compte au nom {P}
le chèque vient du compte joint : {P}
{P}
dites à {G} : la réunion est annulée
je vous écris au sujet du dossier {P}, hospitalisation la semaine dernière
M. {S} est là le samedi ?
une place s'est libérée pour {G} ?
"""),
    "address": lines("""
j'habite {A}
mon adresse est {A}
envoyez-le à cette adresse : {A}
la livraison, c'est {A}
on a déménagé : {A}
Adresse de facturation : {A}
il y a une fuite d'eau, {A}
quelqu'un peut passer demain ? {A}
{A}
voici la nouvelle adresse, {A}, pour votre fichier
le suivi dit livré mais je n'ai rien reçu : {A}
je suis {P}, j'habite {A}
à livrer à {P}, {A}
sur l'interphone c'est {S}, {A}
Mme {S} a déménagé : {A}
retrait possible après 18h, {A}
l'ascenseur est encore en panne ({A})
je suis domicilié {A} mais je loge ailleurs ce mois-ci
le plombier peut venir entre 9h et 12h ? {A}
merci de poster la nouvelle carte ici : {A}
mon bureau est situé {A}
je voudrais changer mon adresse : {A}
une camionnette bloque la sortie, {A}
commande n°3 à livrer : {A}
{G} a besoin d'une visite à domicile : {A}
mon cabinet habituel est situé {A}
la chaudière à entretenir se trouve {A}
pardon, la bonne adresse est {A}
on se retrouve devant chez moi, {A}
sonnez deux fois svp, {A}
j'ai reçu une amende à mon ancienne adresse : {A}
pour la facture, mettez {A}
documents à adresser à {P}, {A}
j'ai réservé l'enlèvement des encombrants, {A}
copropriété {A} : plus de lumière escalier B
le bien concerné par le prêt : {A}
vous pouvez envoyer un relevé papier ? {A}
un taxi pour 6h, départ {A}
les fleurs sont à livrer avant midi, {A}
le gardien n'est là que le matin, {A}
"""),
    "trap": lines("""
La pierre du seuil est fendue
Le rose n'existe plus en taille M
Une bouteille d'huile d'olive s'est cassée
Ce colis, j'aimais mieux l'ancien emballage
La confiture de prune est en rupture ?
Le temps est clément cette semaine
Ça va être un marin d'eau douce
Il y a une colombe coincée dans le garage
C'est parfait, merci
Le petit modèle est épuisé
Je le voudrais en blanc
Le boulanger d'en face est fermé
La fontaine de la cour fuit
La rivière est montée cette nuit
Le marchand de journaux garde mon colis
Le berger allemand des voisins aboie
La roche affleure dans le jardin
La rue est barrée jusqu'à midi
La place de parking est occupée
Le cours du soir commence en mars
La route est glissante ce matin
En avril le bail arrive à échéance
En mai il y a trop de ponts
Vous ouvrez à Pâques ?
Vous livrez le soir du réveillon ?
Le ramadan commence plus tôt cette année
La Toussaint, vous êtes fermés ?
La galette des rois est déjà en vente
J'ai la maladie de Crohn, pas de gluten
Y a-t-il une consultation Parkinson ?
Mon asthme s'est aggravé
Le diabète de type 2 court dans la famille
On peut réserver le vaccin contre le zona ?
Le gardien part à la retraite en juin
Le syndic doit convoquer l'assemblée
Le service RH est en congé
On recrute un caissier à mi-temps
La nouvelle directrice d'agence arrive lundi
Mon Thermomix affiche une erreur
La liseuse Kindle ne charge plus
Excel plante quand j'enregistre
Je l'ai acheté chez Leclerc
L'aspirateur Rowenta fait du bruit
Teams n'a plus de son
Ma Clio a un voyant allumé
La box Orange redémarre sans arrêt
Le pot de Nutella est arrivé cassé
Le total est de 1 250 euros en trois fois
Il manque 12,50 sur le remboursement
J'ai déjà versé 300 euros d'acompte
Les charges ont augmenté de 4 %
Le digicode ne marche pas
Le dossier 48 est toujours ouvert
C'est 30 euros moins cher en ligne
Deux margaritas à emporter
Le maire inaugure la médiathèque
La boîte aux lettres est forcée
Je n'ai pas la monnaie
Le pharmacien ferme à midi
La poubelle jaune n'a pas été vidée
La clémence du contrôleur a ses limites
Du pain aux olives, vous en avez ?
La constance du bruit est insupportable
La chaise en bois est rayée
Le chevalier en plastique manque dans le jouet
La galerie marchande ferme à 20h
Le colis est resté chez le voisin du dessous
La mairie ferme le samedi après-midi
Un olivier en pot, ça se livre ?
La rosée a mouillé les cartons
"""),
    "plain": lines("""
Bonjour, vous ouvrez à quelle heure ?
Mon colis n'est toujours pas arrivé
Pouvez-vous m'envoyer un devis ?
Merci beaucoup, c'est très gentil
Je me suis trompé de taille, je peux échanger ?
La facture ne s'ouvre pas
J'ai besoin d'un rendez-vous en urgence
Impossible de me connecter
Mon mot de passe a expiré
Le chauffage ne démarre pas depuis ce matin
Ok super, à demain
Désolé de vous déranger un dimanche
Combien coûte la livraison express ?
J'ai 38,5 de fièvre
Je voudrais résilier mon abonnement
Mon paiement a été refusé
Vous pouvez me rappeler après 17h ?
Le distributeur a avalé ma carte
Il reste de la place samedi ?
Voici une photo des dégâts
J'ai perdu le ticket de caisse
Faut-il signer le formulaire à la main ?
L'eau dans la cave est remontée
Je ne comprends pas cette ligne sur le relevé
La nuit est confirmée ?
Je demande le remboursement du double prélèvement
Mon ordonnance est prête ?
L'article est arrivé cassé
Les soldes commencent quand ?
Laissez tomber, j'ai trouvé
Je peux payer à la livraison ?
La ligne coupe toutes les cinq minutes
Il manque une pièce dans le carton
Il faut une pièce d'identité ?
Le portail est resté ouvert depuis hier
Vous êtes ouverts entre midi et deux ?
Il me faut un certificat médical
Je ne retrouve plus la confirmation
Vous me tenez au courant aujourd'hui ?
Tout va bien, merci
"""),
    "city": lines("""
Vous livrez à Lyon ?
Demain je suis à Toulouse pour le travail
Le magasin de Nantes est toujours ouvert ?
Depuis Lille le transporteur met combien de temps ?
Vous avez un centre de réparation à Rennes ?
Le train pour Dijon a du retard
Il neige à Grenoble
Je rentre d'Angers jeudi
L'agence de Pau ne répond pas
Je déménage à Annecy le mois prochain
"""),
}, "measure": {
    "common": "Marie|Lucas|Emma|Hugo|Inès|Théo|Clara|Louis|Jade|Arthur|Margaux|Paul|Élodie|Vincent|Aurélie|Benjamin|Justine|Raphaël|Sandrine|Baptiste|Nathalie|Adrien|Caroline|Damien|Virginie",
    "word": "Fleur|Marguerite|Violette|Victoire|Modeste|Prosper|Océane|Ambre|Désiré|Candide",
    "foreign": "Karim|Khadija|Rachid|Yasmine|Ibrahima|Fatoumata|Rui|Inês|Emre|Zeynep|Mihaela|Thanh|Arjun|Francesca|Olena",
    "short": "Ben|Steph|Vince|Lulu|Cath|Fred|Tom|Nath|Jerem|Phil",
    "s_common": "Rousseau|Blanchard|Guérin|Muller|Henry|Perrin|Morin|Mathieu|Clément|Gauthier|Dumont|Lopez|Robin|Gautier|Perez|Renard|Picard|Gaillard|Barbier|Arnaud|Meunier|Lucas|Aubert|Lemaire|Brunet|Renaud|Collet|Leclercq|Vidal|Pichon",
    "s_word": "Boucher|Fleury|Dupuis|Rocher|Maréchal|Prévost|Charpentier|Couturier|Forestier|Poulain",
    "s_foreign": "Haddad|Camara|Konaté|Ferreira|Kaya|Tran|Gomes|Mansouri|Sanchez|Kowalski",
    "s_particle": "de Villiers-Morin|Le Bihan|de Oliveira|Du Pasquier|Saint-Yves",
    "famous": "Lucas Perez|Louis Vidal|Paul Henry|Hugo Lloris|Vincent Cassel|Marie Curie|Benjamin Biolay|Arthur Rimbaud|Caroline Vigneaux|Nathalie Baye|Emma Watson|Lucas Digne|Théo Curin|Paul Pogba|Louis Vuitton|Paul Mathieu|Raphaël Varane|Clara Luciani|Aurélie Dupont|Vincent Clément|Adrien Brody|Lucas Hernandez|Paul Bocuse|Marie Laforêt|Arthur Gautier|Théo Hernandez",
    "regions": [{
        "streets": "rue des Glycines|rue Émile Zola|avenue Aristide Briand|boulevard Clemenceau|place Carnot|chemin de la Forge|allée des Chênes|impasse des Lavandes|rue de l'Église|avenue du Général Leclerc|cours Mirabeau|quai Saint-Vincent|rue Marcel Pagnol|route de Bordeaux|rue des Tanneurs|place des Halles|rue Sainte-Catherine|boulevard des Alliés|chemin de la Source|allée des Mimosas|rue Lafayette|avenue Victor Segoffin|square Berlioz|rue du Faubourg National|impasse des Hirondelles|rue Georges Sand|passage des Arts|rue de la Liberté|lotissement Les Oliviers|rue du 11 Novembre",
        "cities": "Paris:750##|Marseille:130##|Bordeaux:33#00|Nice:06#00|Montpellier:34#00|Reims:51100|Toulon:83#00|Clermont-Ferrand:63#00|Tours:37#00|Limoges:87#00|Amiens:80#00|Metz:57#00|Besançon:25000|La Rochelle:17000|Perpignan:66#00|Chalon-sur-Saône:71100|Boulogne-Billancourt:92100|Saint-Nazaire:44600|Aix-en-Provence:13100|Albi:81000",
        "numbers": "{n}|{n}|{n}|{n}|{n} bis|{n}B|bât. A, {n}",
        "layouts": "{n} {s}, {z} {c}|{n} {s}, {z} {c}|{n} {s} {z} {c}|{n} {s}, {c}|{n} {s}|{n}, {s} - {z} {c}|{n} {s}, {z}|{s}, {c}",
        "abbrev": "avenue=av.|boulevard=bd|chemin=ch.|impasse=imp.|place=pl.",
    }],
    "person": lines("""
allô, {P} à l'appareil, j'ai une question sur ma dernière facture
je me présente : {P}, nouveau locataire du deuxième
{G} vous a envoyé les photos ?
je l'ai remis à {G} vendredi
c'est {G}, je n'arrive pas à vous joindre
rendez-vous de 10h au nom {S}
je voudrais réserver au nom {P}
la prise de sang pour {P} est prête ?
Cher docteur {S}, voici mes examens en pièce jointe
docteur, c'est au sujet du petit {G}, la toux a duré toute la nuit
M. {S} m'avait promis le décompte
{G} ne va pas à l'école aujourd'hui, il nous faut un mot
je viens à la place : {G} a un empêchement
{G} et {G} suivent tous les deux la formation
je vis avec M. {S}
cher syndic, ici la famille {S}, encore une infiltration dans la salle de bain
les voisins, les {S}, ont laissé les vélos sur le palier
vous avez enregistré le paiement pour {P} ?
je vous transmets la pièce d'identité pour {P}
je demande mon jeudi après-midi. {P}
coucou {G}, tu me remplaces dimanche ?
{G} désolé, j'arrive dans dix minutes
joyeux anniversaire {G}
bravo à {G} au rayon charcuterie
les impôts ont été payés par {P}
le prêt est aux deux noms : {P} et {P}
dans ma famille, {G} est déjà client chez vous
pour le téléphone, c'est {G} qui passe
Identité : {P}
adhérent : {P}
où en est le dossier concernant {P} ?
la dernière fois j'ai eu affaire à {G}
vous pouvez me passer Mme {S} ?
le plombier, un certain {S}, n'est pas venu
{S}, au numéro 2, l'ampoule de l'escalier est grillée
il manque le samedi sur le relevé d'heures : {P}
le badge attribué à {P} n'ouvre pas la porte
j'ai fait les horaires à la place : {G} avait la grippe
vous avez {G} avec vous ?
me revoilà, {G}
la trottinette à {G} est encore dans l'entrée
je, {P}, autorise {P} à retirer le colis
je dépose {G} chez le pédiatre à 17h
{G} a tout expliqué au téléphone hier
j'écris pour {P} qui n'a pas WhatsApp
{S} doit annuler le détartrage
le recommandé était pour {S}
ajoutez {G} à la liste du déjeuner
jusqu'à quelle heure reste {G} au magasin ?
si {G} passe, donnez-lui l'enveloppe
le contrat est au nom {P} mais c'est moi qui paie
facture pour {P} merci
deux inscriptions : {P} et {G}
quelqu'un peut avertir {G} pour les lunettes ?
bon, je vois avec {G} et je confirme
{P} sollicite une copie du bail
devis à adresser à M. {S}
la professeure {S} reçoit en visio ?
cordialement, {P}
{G} !! le four fume
on a aussi {G}, deux ans
d'habitude c'est {G} qui m'amène à la salle
le coursier demandait un certain {S}
merci de fermer le compte ouvert par {P}, suite à un décès
formulaire rempli par {P}
{P} présent
dites à {G} : pas la peine d'attendre
pour raison de santé, {P} ne peut pas venir au guichet
le géomètre {S} est sur le chantier ?
encore une place pour {G} au centre aéré ?
"""),
    "address": lines("""
je suis {A}
adresse de livraison : {A}
expédiez ici : {A}
les courses sont à monter au troisième, {A}
nouveau logement depuis lundi : {A}
Domicile : {A}
ça sent le gaz {A}
vous pouvez venir quand ? {A}
adresse {A}
merci de mettre à jour votre fichier : {A}
le livreur ne trouve pas la sonnette, {A}
je m'appelle {P} et je vis {A}
à l'attention : {P} - {A}
sur la porte il y a {S}, {A}
la famille {S}, {A}, demande les comptes
je laisse la clé chez le voisin, {A}
la porte d'entrée ne ferme plus ({A})
pour le contrôle à domicile : {A}
besoin d'un électricien au plus vite, {A}
la nouvelle carte bancaire arrivera bien {A} ?
je travaille {A}, je peux passer à midi
nouvelles coordonnées : {A}
des sacs poubelle traînent devant l'immeuble {A}
vous récupérez le retour ? {A}
{G} attend l'infirmière {A}
la pharmacie de garde, c'est bien {A} ?
fuite au toit dans l'immeuble {A}
attention, le bon numéro : {A}
tu viens me chercher ? {A}
à déposer chez le concierge, {A}
l'avis de contravention indique {A}, c'est faux
coordonnées pour le reçu : {P}, {A}
recommandé à envoyer à {P}, chez {S}, {A}
la pose de la cuisine, c'est bien {A} ?
réunion des copropriétaires à 19h, {A}
la maison à assurer se situe {A}
le chéquier est à expédier {A}
transport médical à 8h depuis {A}
le gâteau est à livrer pour 16h : {A}
plus d'eau depuis deux heures {A}
"""),
    "trap": lines("""
Une fleur sur le paquet, c'est possible ?
La marguerite du logo est mal imprimée
Le sirop à la violette est en stock ?
Quelle victoire samedi soir
Le prix reste modeste
L'entreprise prospère malgré tout
La vue est océane depuis la chambre
La bière ambrée est en promo
Le créneau désiré n'est plus libre
Vous êtes bien candide de le croire
Le boucher ferme le lundi
Le rocher au chocolat a fondu
Le maréchal-ferrant passe jeudi
Le charpentier n'est pas venu
Le couturier a fini les ourlets
Le poulain est né cette nuit
L'allée est pleine de feuilles
L'impasse est mal éclairée
Le boulevard est embouteillé
Le lotissement n'a pas la fibre
La formation débute en janvier
En septembre ça nous arrange
La pause d'août, vous la faites ?
Vous êtes ouverts le 14 juillet ?
Les chocolats pour l'Épiphanie sont arrivés ?
Pour l'Aïd il me faut une grosse commande
Le carême a commencé, pas de dessert
Le Black Friday vaut aussi en ligne ?
Ma grand-mère a la maladie d'Alzheimer
J'ai une thyroïdite de Hashimoto
Le test cœliaque est positif
La mononucléose est encore contagieuse ?
Ma tension est à 14/9
L'infirmière du cabinet a été adorable
Le comptable a bouclé le bilan
Ils cherchent un gestionnaire de paie
Le directeur reçoit sur rendez-vous
La boulangère prend sa retraite cet été
Carrefour a mis le mauvais substitut
Mon aspirateur Dyson n'aspire plus
L'imprimante Epson ne se connecte pas
Ma friteuse Moulinex affiche une erreur
Je voulais la doudoune Decathlon en M
La Twingo consomme beaucoup
PowerPoint n'ouvre pas le fichier
Zoom me déconnecte sans arrêt
Ma messagerie est saturée
L'appli de La Poste n'envoie pas le code
Les madeleines Saint Michel sont à moitié prix
Ça fait 45,90 en tout
La régularisation est de 212 euros
Soit 3 mensualités de 150
Le taux est à 3,2 %
Classe énergie B
Le contrat dure 24 mois
Le 38 taille petit
Le vol part à 6h40
Il manque 80 euros sur ma paie
Le terminal n'imprime pas
Il faut un timbre fiscal de 25 euros ?
La chandeleur, vous faites une offre crêpes ?
Les calendriers de l'avent sont là ?
Vous livrez la veille de Noël ?
La quête de la paroisse est dimanche
La chasse aux œufs est annulée
La place du marché sera fermée aux voitures
Le cours de l'or a monté
Le serrurier arrive dans une heure
La marée montante a inondé le parking
Les violettes de Toulouse en confiserie, vous en avez ?
"""),
    "plain": lines("""
Salut, vous êtes ouverts le dimanche ?
La livraison a trois jours de retard
Je peux avoir le dernier catalogue ?
Merci pour votre patience
Ce n'est pas la couleur commandée
Je n'ai jamais reçu le mail de confirmation
Je peux avancer la consultation ?
Le site affiche une page blanche
J'ai oublié mon identifiant
Les radiateurs restent froids
Ça me convient très bien
Excusez l'heure tardive
Il faut combien de temps pour être remboursé ?
J'ai très mal au dos
Je veux fermer mon compte
J'ai été débité deux fois
Rappelez-moi dès que possible
Le guichet automatique ne donne pas d'argent
Il y a une disponibilité vendredi soir ?
Je vous envoie une capture d'écran
La garantie couvre l'écran ?
Dois-je apporter les originaux ?
Le garage est inondé
Le tarif a changé sans préavis
Demain je suis du matin
Merci d'annuler ce montant
Faut-il commander le médicament ?
Le paquet était déjà ouvert
Le salaire tombe quand ?
Pas de souci, je m'en suis occupé
Vous prenez les espèces ?
Pas de wifi dans la chambre
Les vis ne sont pas dans la boîte
Il faut une ordonnance pour ça ?
La lumière du hall reste allumée
Vous faites la journée continue ?
Il me faut une attestation pour mon employeur
J'ai clôturé la demande en ligne
J'attends de vos nouvelles
Parfait, merci pour tout
"""),
    "city": lines("""
Vous avez une boutique à Paris ?
Je pars pour Marseille samedi matin
On peut retirer le jour même à Bordeaux ?
Le bureau de Reims est fermé
Je suis sur la route depuis Tours
Grève des bus à Nice aujourd'hui
Le fournisseur de Metz ne répond pas
C'est combien pour expédier à Limoges ?
Mon collègue de Toulon arrive lundi
Des techniciens du côté de Montpellier ?
"""),
}}
