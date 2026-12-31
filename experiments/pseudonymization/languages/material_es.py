"""Invented Spanish material (Spain). "|" separates names; one sentence per line."""


def lines(s):
    return [x.strip() for x in s.strip().split("\n")]


M = {"choose": {
    "common": "Lucía|Javier|María|Carlos|Paula|Alejandro|Laura|Sergio|Marta|Pablo|Cristina|David|Elena|Adrián|Sara|Rubén|Carmen|Iván|Raquel|Diego|Nuria|Álvaro|Silvia|Víctor|Beatriz",
    "word": "Rosario|Luz|Rocío|Pilar|Dolores|Consuelo|Mercedes|Paz|León|Nieves",
    "foreign": "Mohamed|Fátima|Ionut|Andreea|Yeimy|Brayan|Wilmer|Li Na|Oksana|Amadou|Giulia|Hamza|Gurpreet|Jhoana|Youssef",
    "short": "Javi|Luci|Álex|Pau|Cris|Dani|Santi|Bea|Rafa|Manu",
    "s_common": "García|González|Rodríguez|Fernández|López|Martínez|Sánchez|Pérez|Gómez|Martín|Jiménez|Ruiz|Hernández|Díaz|Moreno|Muñoz|Álvarez|Romero|Alonso|Gutiérrez|Navarro|Torres|Domínguez|Vázquez|Ramos|Gil|Ramírez|Serrano|Suárez|Ortega",
    "s_word": "Iglesias|Blanco|Delgado|Castillo|Rubio|Campos|Guerrero|Calvo|Prieto|Cabello",
    "s_foreign": "El Fassi|Popescu|Mamani|Wang|Kovalenko|Diallo|Rossi|Benjelloun|Quishpe|Singh",
    "s_particle": "García Moreno|de la Fuente|López de Haro|San José|Pérez-Ossorio",
    "famous": "Álex Rodríguez|Pablo Iglesias|Javier Bardem|Carlos Sainz|Alejandro Sanz|David Bisbal|Paula Vázquez|Sergio Ramos|Sara Carbonero|Diego Torres|Álex González|David Delgado|Rafa Nadal|Víctor Manuel|Marta Sánchez|Laura Pausini|Sergio Rodríguez|David Muñoz|Elena Anaya|Cristina Pedroche|Álvaro Morata|Adrián López|Paula Echevarría|Carmen Machi|David Gil|Dani Martín|Manu Sánchez|Rubén Blanco|Javier Fernández|Víctor Ruiz|Sergio García|Marta Domínguez|Carlos Moreno|Alejandro Blanco|Cristina Rubio|Dani Rovira|Bea Alonso|Raquel Sánchez|Diego López|Laura Gil|Nuria Roca",
    "regions": [{
        "streets": "Calle Mayor|Calle del Carmen|Avenida de la Constitución|Plaza de España|Calle San Vicente|Paseo de las Delicias|Calle Real|Avenida de Andalucía|Calle Miguel Hernández|Camino de los Molinos|Calle Cervantes|Ronda de Toledo|Calle Alfonso X el Sabio|Travesía del Horno|Avenida de los Olivos|Calle Goya|Plaza del Ayuntamiento|Calle Federico García Lorca|Carretera de Granada|Calle Nueva|Paseo de Gracia|Calle Ramón y Cajal|Glorieta de Bilbao|Calle San Juan de Dios|Avenida del Mediterráneo|Calle Velázquez|Calle Menéndez Pelayo|Rambla de Méndez Núñez|Calle de la Fuente Vieja|Urbanización Los Almendros",
        "cities": "Madrid:280##|Valencia:460##|Sevilla:410##|Zaragoza:500##|Málaga:290##|Murcia:300##|Bilbao:480##|Alicante:030##|Córdoba:140##|Valladolid:470##|Vigo:362##|Gijón:332##|Albacete:020##|Logroño:260##|Getafe:289##|Alcalá de Henares:288##|Jerez de la Frontera:114##|Teruel:440##|Cuenca:160##|Mataró:083##",
        "numbers": "{n}|{n}|{n}|{n}, 3º B|{n}, 1º izda|{n}, bajo|nº {n}|{n}, 2º 4ª",
        "layouts": "{s} {n}, {z} {c}|{s} {n}, {z} {c}|{s} {n}, {c}|{s} {n} {c}|{s} {n}|{s}, {n} - {z} {c}|{s} {n}, {z}|{s}, {c}",
        "abbrev": "Calle=C/|Avenida=Avda.|Plaza=Pza.|Paseo=Pº|Carretera=Ctra.",
    }],
    "person": lines("""
hola, soy {P}, quería saber cómo va mi pedido
Buenos días, me llamo {P} y quería pedir cita
ayer se lo mandé a {G}
{G} me dijo que os escribiera por aquí
perdón por el retraso, soy {G}
la reserva está a nombre de {P}
¿podéis poner el paquete a nombre de {P}?
¿ya están los resultados de {P}?
Dr. {S}, le escribo por la receta
buenas tardes Sra. {S}, la niña sigue con fiebre
he hablado con el Sr. {S} esta mañana y me dijo que esperase
{G} no llega a las 15, ¿se puede cambiar?
mañana pasa {G} a recogerlo
mesa para {G} y {G} el sábado por la noche
escribo de parte de la señora {S}, por teléfono no oye bien
buenas, soy {S} del tercero
los vecinos {S} dejan siempre el portal abierto
{P} ha pagado la cuota, ¿lo comprobáis?
adjunto la baja médica de {P}
solicito vacaciones del 3 al 10. Gracias, {P}
oye {G}, ¿me cambias el turno del jueves?
{G}, llámame cuando tengas un momento
¡muchas gracias {G}!
quería agradecer a {G} el trato en la tienda
la transferencia la hizo {P}
el titular de la cuenta es {P}
en mi familia {G} también tiene la tarjeta
el coche lo va a recoger {G}
Nombre: {P}
paciente: {P}
dietas de {P}, ¿falta algo?
¿con quién hablo? antes me atendió {G}
me pasasteis con la señora {S} pero se cortó
el técnico, el señor {S}, venía a las 9
soy {S}, puerta 4, la caldera otra vez parada
en las horas de {P} hay un error
{P} no ha recibido la nómina
he cubierto a {G} en caja, apuntad mis horas
¿está {G}?
soy yo otra vez, {G}
el perro de {G} ladra toda la noche
la autorización la firma {P} a favor de {P}
hoy acompaño a {G} a la consulta
{G} llamó ayer dos veces y nadie contestó
hola, llamo de parte de {P}
{S} anula la sesión de fisio
la maceta rota es de {S}, no mía
¿podéis apuntar a {G} a la cena de empresa?
¿a qué hora sale hoy {G}?
si ves a {G} dile que tengo las llaves
la tarjeta está a nombre de {P} y no pasa
el recibo a nombre de {P} por favor
dos altas, una para {P} y otra para {G}
avisad a {G}, el sofá llega el jueves
vale, pues pregunto a {G}
yo, {P}, comunico la baja del contrato
mandad el presupuesto al señor {S}
¿la Dra. {S} pasa consulta los viernes?
hasta mañana, {G}
¿{G}? ¿{G}? contestad porfa
en casa también está {G}, de seis años
en su clase también está {G}
el repartidor lo dejó a un tal {S}
quiero cancelar la cuenta de {P}
el cheque es de {P}
{P}
decidle a {G} que se anula la reunión
escribo por el ingreso de {P} la semana pasada
¿el señor {S} está los sábados?
¿ha quedado alguna plaza para {G}?
"""),
    "address": lines("""
vivo en {A}
mi dirección es {A}
enviadlo a {A}, gracias
la entrega es en {A}
nos hemos mudado, ahora estamos en {A}
Dirección de facturación: {A}
hay una fuga de agua en {A}
¿puede venir alguien mañana a {A}?
{A}
os paso la dirección nueva, {A}, para que la cambiéis
pone entregado pero en {A} no ha llegado nada
soy {P} y vivo en {A}
envío para {P}, {A}
en el telefonillo pone {S}, {A}
la señora {S} se ha mudado a {A}
se puede recoger en {A} a partir de las 18
el ascensor de {A} está otra vez averiado
estoy empadronado en {A} pero ahora vivo en otro sitio
¿puede pasar el fontanero por {A} entre las 9 y las 12?
mandad la tarjeta nueva a {A} por favor
mi oficina está en {A}
quiero cambiar mi dirección: {A}
hay una furgoneta bloqueando el vado en {A}
el pedido 3 va a {A}
{G} necesita visita a domicilio en {A}
mi centro de salud es el de {A}
la caldera para revisar está en {A}
perdón, la correcta es {A}, no la de antes
quedamos en la puerta, {A}
llamad dos veces, {A}
me ha llegado una multa a {A} y ya no vivo allí
para la factura poned {A}
documentación para {P}, {A}
he pedido la recogida de muebles en {A}
comunidad de {A}: sin luz en la escalera B
el piso de la hipoteca es el de {A}
¿me enviáis el extracto en papel a {A}?
un taxi a las 6 en {A}
las flores a {A} antes de las 12
en {A} el portero solo está por las mañanas
"""),
    "trap": lines("""
El rosario de la abuela se rompió
La luz se ha ido otra vez
El rocío ha mojado todo el toldo
El pilar del garaje está rayado
Tengo dolores en la espalda
Me sirve de consuelo saber que llega hoy
Los Mercedes aparcan delante del vado
A ver si nos dejan en paz con la obra
En el zoo nació un león
Las nieves han cortado el puerto
La iglesia toca a las doce
El blanco está agotado
Lo noto muy delgado al perro
El castillo hinchable cuesta 80 euros
Lo quiero en rubio ceniza
Los campos están inundados
El guerrero del videojuego no carga
Se ha quedado calvo el cepillo
Me queda muy prieto el cinturón
Hay un cabello en el paquete
La calle está cortada hasta mediodía
La plaza de garaje está ocupada
El paseo marítimo está en obras
El camino al almacén es de tierra
En abril vence el alquiler
Mayo lo tenemos completo
¿Abrís en Semana Santa?
¿Repartís en Nochebuena?
El Ramadán empieza antes este año
El día del Pilar cerramos
Para Reyes haced el pedido ya
Tengo la enfermedad de Crohn, sin gluten
¿Hay consulta de Parkinson?
El asma me ha empeorado
La diabetes tipo 2 me viene de familia
¿Puedo pedir la vacuna del herpes zóster?
El conserje se jubila en junio
El administrador tiene que convocar la junta
En recursos humanos están de vacaciones
Buscamos cajera a media jornada
El nuevo director de sucursal empieza el lunes
Mi Thermomix da error
El Kindle no carga
Excel se cierra al guardar
Lo compré en Mercadona
La Roomba hace un ruido raro
En Teams no se oye nada
Mi Seat Ibiza tiene un testigo encendido
El router de Movistar se reinicia solo
El bote de Nocilla llegó roto
El total son 1.250 euros en tres plazos
Faltan 12,50 en la devolución
Ya he ingresado 300 euros de señal
La cuota ha subido un 4 %
El código del portal no va
El expediente 48 sigue abierto
En la web está 30 euros más barato
Dos margaritas para llevar
El alcalde inaugura la biblioteca
Han forzado el buzón
No tengo cambio
La farmacia cierra a mediodía
No han vaciado el contenedor amarillo
La corona de flores llega el viernes
El mercedes de juguete viene sin ruedas
La paz que se respira en el balneario no tiene precio
El escritorio tiene un tornillo suelto
Que no me venga con rosarios de excusas
El carpintero no ha venido
El ayuntamiento cierra los sábados
"""),
    "plain": lines("""
Buenos días, ¿a qué hora abrís?
Mi paquete sigue sin llegar
¿Me podéis mandar un presupuesto?
Muchas gracias, muy amables
Me he equivocado de talla, ¿puedo cambiarlo?
La factura no se abre
Necesito una cita urgente
No puedo entrar en mi cuenta
La contraseña ha caducado
La calefacción no arranca desde esta mañana
Vale perfecto, hasta luego
Perdonad que moleste en domingo
¿Cuánto cuesta el envío urgente?
Tengo 38,5 de fiebre
Quiero darme de baja
Me han rechazado el pago
¿Me llamáis después de las 17?
El cajero se ha tragado la tarjeta
¿Queda sitio el sábado?
Os mando foto del daño
He perdido el ticket
¿Hay que firmar el impreso en original?
El agua del trastero ha vuelto a subir
No entiendo este concepto del recibo
¿Está confirmado el turno de noche?
Quiero que me devolváis el cobro doble
¿Está lista mi receta?
El artículo llegó roto
¿Cuándo empiezan las rebajas?
Nada, ya lo he resuelto
¿Puedo pagar contra reembolso?
La llamada se corta cada cinco minutos
Falta una pieza en la caja
¿Hay que llevar el DNI?
La verja está abierta desde ayer
¿Abrís a mediodía?
Necesito el justificante médico
No encuentro la confirmación
¿Me decís algo hoy?
Todo bien, gracias
"""),
    "city": lines("""
¿Enviáis a Madrid?
Mañana estoy en Valencia por trabajo
¿La tienda de Sevilla sigue abierta?
¿Cuánto tarda el mensajero desde Zaragoza?
¿Tenéis servicio técnico en Málaga?
El tren a Bilbao va con retraso
En Teruel está nevando
Vuelvo de Murcia el jueves
La oficina de Vigo no contesta
El mes que viene me traslado a Alicante
"""),
}, "measure": {
    "common": "Ana|Miguel|Isabel|Francisco|Patricia|Antonio|Andrea|Manuel|Irene|Jorge|Alba|Alberto|Natalia|Fernando|Claudia|Óscar|Eva|Roberto|Lorena|Héctor|Noelia|Enrique|Sonia|Gonzalo|Verónica",
    "word": "Esperanza|Gloria|Soledad|Amparo|Estrella|Concepción|Salvador|Máximo|Alegría|Violeta",
    "foreign": "Karim|Aicha|Mihai|Ramona|Yuliana|Jefferson|Edison|Xiaoming|Natalia Ivanova|Ousmane|Paolo|Bilal|Harjit|Marisol|Rachid",
    "short": "Migue|Isa|Fran|Patri|Toni|Nati|Fer|Quique|Vero|Gonza",
    "s_common": "Castro|Ortiz|Sanz|Marín|Núñez|Medina|Garrido|Santos|Lozano|Cano|Cruz|Méndez|Herrera|Peña|Flores|Cabrera|Vega|Fuentes|Carrasco|Diez|Reyes|Caballero|Nieto|Aguilar|Pascual|Santana|Herrero|Montero|Hidalgo|Giménez",
    "s_word": "Vidal|Mora|Rivas|Soler|Bravo|Vera|Pastor|Ferrer|Lorenzo|Parra",
    "s_foreign": "Amrani|Ionescu|Condori|Chen|Shevchenko|Camara|Bianchi|Alaoui|Chiluisa|Kaur",
    "s_particle": "Sánchez Romero|del Río|Díaz de Cerio|Santa Cruz|Ruiz-Toledano",
    "famous": "Antonio Banderas|Antonio Orozco|Ana Rosa|Miguel Bosé|Fernando Alonso|Jorge Lorenzo|Roberto Leal|Eva González|Isabel Pantoja|Manuel Carrasco|Alberto Contador|Francisco Rivera|Enrique Iglesias|Toni Cantó|Andrea Duro|Fernando Tejero|Irene Montero|Natalia Verbeke|Óscar Mora|Jorge Fernández|Claudia Vieira|Paolo Vasile|Ana Peña|Antonio Flores|Miguel Ferrer|Fran Rivera|Isabel Gemio|Jorge Sanz|Roberto Carlos|Alba Flores|Héctor Herrera|Gonzalo Castro|Enrique Ponce|Antonio Reyes|Manuel Santana|Alberto Garrido|Francisco Nieto|Patricia Conde|Sonia Ferrer",
    "regions": [{
        "streets": "Calle del Sol|Calle San Antonio|Avenida de la Libertad|Plaza Mayor|Calle Santa Clara|Paseo de la Alameda|Calle Ancha|Avenida de Portugal|Calle Rosalía de Castro|Camino del Cementerio Viejo|Calle Quevedo|Ronda de Poniente|Calle Isabel la Católica|Travesía de la Iglesia|Avenida de los Pinos|Calle Zurbarán|Plaza de la Merced|Calle Antonio Machado|Carretera de Extremadura|Calle Larga|Paseo del Prado|Calle Severo Ochoa|Glorieta de la Estación|Calle San Francisco de Asís|Avenida Reina Sofía|Calle Murillo|Calle Jacinto Benavente|Rambla de Catalunya|Calle del Olmo|Urbanización El Mirador",
        "cities": "Barcelona:080##|Granada:180##|Palma:070##|Las Palmas de Gran Canaria:350##|Santander:390##|Toledo:450##|Burgos:090##|Salamanca:370##|Pamplona:310##|San Sebastián:200##|Almería:040##|León:240##|Huelva:210##|Lugo:270##|Móstoles:289##|Sabadell:082##|Dos Hermanas:417##|Ponferrada:244##|Segovia:400##|Elche:032##",
        "numbers": "{n}|{n}|{n}|{n}, 4º C|{n}, 2º dcha|{n}, ático|núm. {n}|{n}, portal 3, 1º A",
        "layouts": "{s} {n}, {z} {c}|{s} {n}, {z} {c}|{s} {n}, {c}|{s} {n} {c}|{s} {n}|{s}, {n} - {z} {c}|{s} {n}, {z}|{s}, {c}",
        "abbrev": "Calle=C/|Avenida=Av.|Plaza=Pl.|Paseo=Pº|Carretera=Ctra.",
    }],
    "person": lines("""
buenas, {P} al habla, tengo una duda con el último recibo
me presento: {P}, nuevo inquilino del segundo
¿{G} os ha mandado ya las fotos?
se lo di a {G} el viernes
soy {G}, no consigo llamaros
cita de las 10 a nombre de {S}
quería reservar a nombre de {P}
¿está la analítica de {P}?
Estimado doctor {S}, le adjunto mis pruebas
doctora, le escribo por {G}, ha tosido toda la noche
el señor {S} me prometió las cuentas
hoy {G} no va al cole, necesitamos justificante
voy yo en lugar de {G}
{G} y {G} hacen los dos el curso
vivo con el señor {S}
estimado administrador, somos la familia {S}, otra vez humedad en el baño
los {S} de arriba han dejado las bicis en el rellano
¿habéis registrado el pago de {P}?
os reenvío el DNI de {P}
pido libre el jueves por la tarde. {P}
ey {G} ¿me cubres el domingo?
{G} perdona, llego en diez minutos
feliz cumple {G}
felicitad a {G} de la charcutería
el impuesto lo ha pagado {P}
la hipoteca está a nombre de {P} y {P}
en mi familia {G} ya es cliente vuestro
el móvil lo recoge {G}
Nombre y apellidos: {P}
socio: {P}
¿cómo va el expediente de {P}?
la última vez me atendió {G}
¿me podéis pasar con la Sra. {S}?
el fontanero, un tal {S}, no ha aparecido
soy {S}, del número 2, se ha fundido la luz de la escalera
en el registro de horas de {P} falta el sábado
la tarjeta de fichar de {P} no abre la puerta
hice el turno de {G}, avisad a la oficina
¿tenéis ahí a {G}?
aquí estoy de nuevo, {G}
la bici de {G} sigue en el portal
yo, {P}, autorizo a {P} a recogerlo
llevo a {G} al pediatra a las 17
{G} ya lo explicó todo ayer por teléfono
escribo en nombre de {P}, que no usa WhatsApp
{S} tiene que anular la limpieza dental
el certificado era para {S}
añadid a {G} a la lista de la comida
¿hasta qué hora está {G} en la tienda?
si pasa {G}, dadle el sobre
el seguro está a nombre de {P} pero lo pago yo
factura para {P}, por favor
dos inscripciones: {P} y {G}
¿alguien puede avisar a {G} de que ya están las gafas?
bueno, lo hablo con {G} y confirmo
{P} solicita copia del contrato
el presupuesto a la atención del señor {S}
¿la profesora {S} atiende por videollamada?
un saludo, {P}
¡{G}! que sale humo del horno
también tenemos a {G}, de dos años
normalmente me lleva {G} al gimnasio
el mensajero preguntaba por un tal {S}
dad de baja la línea de {P} por defunción
el formulario lo ha rellenado {P}
{P} presente
decidle a {G} que no me espere
por motivos de salud {P} no puede ir a la ventanilla
¿el aparejador {S} está hoy en la obra?
¿queda hueco para {G} en el campamento?
"""),
    "address": lines("""
estoy en {A}
dirección de envío: {A}
mandadlo sin problema a {A}
la compra hay que subirla a {A}
desde el lunes vivimos en {A}
Domicilio: {A}
huele a gas en {A}
¿cuándo podéis pasaros por {A}?
dirección {A}
actualizad mis datos: {A}
el repartidor no encuentra el timbre en {A}
me llamo {P} y resido en {A}
a la atención de {P} - {A}
en la puerta pone {S}, {A}
los {S} de {A} piden copia de las cuentas
dejo la llave al vecino, {A}
el portal de {A} no cierra
para la inspección en casa: {A}
necesito un electricista en {A} cuanto antes
¿la tarjeta nueva llegará a {A}?
trabajo en {A} y puedo recoger a mediodía
nuevas señas: {A}
hay bolsas de basura delante de {A}
¿recogéis la devolución en {A}?
{G} espera a la enfermera en {A}
¿la farmacia de guardia es la de {A}?
gotera en el tejado del bloque de {A}
ojo, el número bueno es {A}
pásame a buscar por {A}
dejadlo en conserjería, {A}
en la denuncia pone {A} y está mal
datos para el recibo: {P}, {A}
burofax para {P} en casa de {S}, {A}
el montaje de la cocina es en {A}, ¿verdad?
junta de vecinos a las 19 en {A}
la vivienda a asegurar está en {A}
enviad el talonario a {A}
ambulancia programada a las 8 desde {A}
la tarta a {A} para las 16
sin agua desde hace dos horas en {A}
"""),
    "trap": lines("""
La esperanza es que llegue antes del puente
Fue una gloria verlo arreglado
La soledad del parking de noche da miedo
La ley de amparo no tiene nada que ver
Pedí el modelo con la estrella
La Inmaculada Concepción es festivo
El salvador del día fue el generador
El máximo son cinco por cliente
Qué alegría, por fin
La violeta del balcón se ha secado
La mora mancha muchísimo
El cava brut está de oferta
¡Bravo por el equipo!
La vera del río está embarrada
El pastor alemán ladra sin parar
El ferrocarril está cortado
La parra da sombra al patio
Las vegas del río se han inundado
Este vino tiene mucha solera
El solar de al lado está en venta
La ronda está atascada
La glorieta no tiene semáforo
La travesía es de sentido único
La urbanización no tiene fibra
El curso empieza en enero
En septiembre nos viene mejor
¿Cerráis en agosto?
¿Abrís el 12 de octubre?
¿Tenéis roscón de Reyes?
Para la fiesta del Cordero quiero un pedido grande
En Cuaresma no tomo dulces
¿El Black Friday vale en la web?
Mi abuela tiene Alzheimer
Tengo Hashimoto
La prueba de celiaquía salió positiva
¿La mononucleosis sigue contagiando?
Tengo la tensión a 14/9
La enfermera fue un encanto
El gestor ya ha cerrado las cuentas
Buscan un técnico de nóminas
El director atiende con cita previa
La panadera se jubila en verano
Carrefour me ha cambiado el producto
Mi Dyson ya no aspira
La impresora Epson no conecta
La freidora Cecotec marca error
Quería el plumas de Zara en talla M
El Corsa gasta mucho
PowerPoint no abre el archivo
Zoom me echa todo el rato
Tengo el buzón lleno
La app de Correos no manda el código
Las galletas María están al 2x1
Han sido 45,90 en total
La regularización son 212 euros
Son 3 cuotas de 150
El interés es del 3,2 %
Calificación energética B
El contrato dura 24 meses
La 38 talla pequeña
El vuelo sale a las 6.40
Me faltan 80 euros en la nómina
El datáfono no imprime
¿Hace falta pagar la tasa antes?
¿Han llegado los calendarios de adviento?
¿Repartís la víspera de Navidad?
La cabalgata corta el centro
El Gordo de la lotería no nos ha tocado
La Feria empieza el martes
El puente de la Constitución no estamos
"""),
    "plain": lines("""
Hola, ¿abrís los domingos?
El envío lleva tres días de retraso
¿Me pasáis el catálogo nuevo?
Gracias por la paciencia
Ese no es el color que pedí
No me llegó el correo de confirmación
¿Puedo adelantar la consulta?
La web se queda en blanco
He olvidado mi usuario
Los radiadores siguen fríos
Me parece estupendo
Disculpad las horas
¿Cuánto tarda el reembolso?
Me duele mucho la espalda
Quiero cerrar la cuenta
Me lo han cobrado dos veces
Llamadme en cuanto podáis
El cajero no da dinero
¿Hay algo libre el viernes por la tarde?
Os envío una captura
¿La garantía cubre la pantalla?
¿Tengo que llevar los originales?
El garaje se ha inundado
Han cambiado la tarifa sin avisar
Mañana voy de mañana
Anulad el importe, por favor
¿Hay que encargar el medicamento?
El paquete venía abierto
¿Cuándo ingresan el sueldo?
Tranquilos, ya está hecho
¿Aceptáis efectivo?
No llega el wifi al dormitorio
No vienen los tornillos
¿Para eso hace falta receta?
La luz del rellano se queda encendida
¿Hacéis horario continuo?
Necesito un certificado para la empresa
He cerrado la solicitud por internet
Quedo a la espera
Perfecto, gracias por todo
"""),
    "city": lines("""
¿Tenéis tienda en Barcelona?
El sábado por la mañana salgo para Granada
¿Se puede recoger en el día en Toledo?
La oficina de Burgos está cerrada
Estoy volviendo de Santander
Huelga de autobuses en Salamanca
El proveedor de Lugo no responde
¿Cuánto cuesta enviar a Palma?
El compañero de Huelva llega el lunes
¿Hay técnicos por la zona de Pamplona?
"""),
}}
