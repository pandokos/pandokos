"""Invented English material (UK and US). "|" separates names; one sentence per line."""


def lines(s):
    return [x.strip() for x in s.strip().split("\n")]


M = {"choose": {
    "common": "Emma|James|Olivia|Daniel|Sophie|Michael|Charlotte|Thomas|Emily|Matthew|Jessica|Andrew|Lauren|Joshua|Hannah|Ryan|Megan|David|Chloe|Nathan|Rachel|Kevin|Laura|Brian|Amanda",
    "word": "Grace|Will|Hope|May|Mark|Rose|Bill|Joy|Jack|Iris",
    "foreign": "Piotr|Agnieszka|Priya|Arjun|Ayesha|Imran|Andreea|Chidi|Ngozi|Carlos|Ximena|Wei|Thi Lan|Oluwaseun|Fatuma",
    "short": "Mike|Jess|Tom|Liz|Dan|Becky|Andy|Kate|Josh|Sam",
    "s_common": "Smith|Jones|Taylor|Williams|Davies|Evans|Thomas|Johnson|Roberts|Walker|Wright|Robinson|Thompson|Hughes|Edwards|Lewis|Harris|Clarke|Patterson|Jackson|Turner|Morgan|Cooper|Bennett|Morris|Watson|Harrison|Kelly|Simmons|Barnes",
    "s_word": "Baker|Brown|Green|Hill|Wood|Young|King|Cook|Page|Bird",
    "s_foreign": "Kowalski|Patel|Khan|Popa|Okafor|Ramirez|Zhang|Nguyen|Begum|Silva",
    "s_particle": "O'Neill|McAllister|Smith-Carter|Van der Merwe|De Souza",
    "famous": "Will Smith|Michael Jackson|Emma Watson|Tom Hughes|Andy Murray|Jack Black|Kevin Hart|Jessica Alba|Joshua Jackson|James Brown|Michael Jordan|David Walker|Michael Morris|James Cook|Thomas Cook|Olivia Cooper|Tom Jones|Brian May|Kate Bush|Tom Hill|Ryan Reynolds|Chloe Kelly|Emma Bunton|Michael Wood|Tom Daniel|Sam Smith|Liz Taylor|Rose Kelly|Jack Johnson|David Jones|Will Young|James Taylor|Robinson Crusoe|Tom Cooper|Jess Glynne|Liz Smith|Matthew Wright|Daniel Craig",
    "regions": [{
        "streets": "High Street|Church Lane|Baker Street|Victoria Road|Mill Lane|Station Road|Queens Drive|Kingfisher Close|Orchard Way|Park Crescent|Albert Terrace|Meadow View|Chapel Hill|Elm Grove|The Green",
        "cities": "Leeds:LS# #??|Bristol:BS# #??|Sheffield:S## #??|York:YO## #??|Norwich:NR# #??|Coventry:CV# #??|Exeter:EX# #??|Swindon:SN# #??|Luton:LU# #??|Little Marlow:SL# #??",
        "numbers": "{n}|{n}|{n}|{n}|{n}a|Flat 2, {n}|{n}B",
        "layouts": "{n} {s}, {c} {z}|{n} {s}, {c} {z}|{n} {s}, {c}|{n} {s} {c}|{n} {s}|{n} {s}, {z}|{s}, {c} {z}|{n} {s}, {c}, {z}",
        "abbrev": "Street=St|Road=Rd|Lane=Ln|Drive=Dr|Crescent=Cres",
    }, {
        "streets": "Oak Avenue|Maple Street|Washington Boulevard|Cedar Lane|Sunset Drive|Pine Court|Lakeview Road|Franklin Street|Hickory Circle|Riverside Parkway|Magnolia Place|Highland Avenue|Birchwood Trail|2nd Street|West 43rd Street",
        "cities": "Springfield, IL:627##|Austin, TX:787##|Portland, OR:972##|Columbus, OH:432##|Tucson, AZ:857##|Raleigh, NC:276##|Boise, ID:837##|Madison, WI:537##|Albany, NY:122##|Cedar Falls, IA:506##",
        "numbers": "{n}|{n}0|{n}5|1{n}2|{n}, Apt 4B|{n}, Unit 12",
        "layouts": "{n} {s}, {c} {z}|{n} {s}, {c} {z}|{n} {s}, {c}|{n} {s}|{n} {s} {c} {z}|{n} {s}, {z}|{s}, {c}",
        "abbrev": "Street=St|Avenue=Ave|Boulevard=Blvd|Drive=Dr|Court=Ct|Road=Rd|Place=Pl",
    }],
    "person": lines("""
hi, it's {P}, just checking on my order
Good morning, my name is {P} and I'd like to book an appointment
sent it to {G} yesterday
{G} told me to message you on here
sorry I'm running late, it's {G}
the booking is under {P}
can you put the parcel under {P} please?
Are the results for {P} ready? My husband can collect them
Dr. {S}, I'm writing about my repeat prescription
hello Mrs {S}, the boiler man never turned up
spoke to Mr {S} this morning and he said to wait
{G} can't make 3pm, can we move it?
{G} will pick it up tomorrow
table for {G} and {G} on Saturday
I'm writing for Ms {S}, she isn't great on the phone
morning, this is {S} from flat 3
the {S} family keep leaving the front door open
{P} has paid the service charge, can you check?
attached is the sick note for {P}
I'd like annual leave from the 3rd to the 10th. Thanks, {P}
hey {G}, can you take my Thursday shift?
{G}, give me a ring when you get a sec
thanks so much {G}!
just wanted to say {G} was brilliant in the shop today
the transfer came from {P}
the account holder is {P}
someone in my family, {G}, has the same loyalty card
the person collecting the car is {G}
Name: {P}
patient: {P}
expense claim for {P}, is anything missing?
who am I talking to? earlier it was {G}
you put me through to Mrs {S} but the line dropped
the engineer, Mr {S}, was due at 9
{S} here, flat 4, heating's off again
there's a mistake in the hours on the payslip for {P}
{P} hasn't received a payslip this month
I covered for {G} on the till, please log my hours
is {G} there?
it's me again, {G}
{G}'s dog barks all night
the form is signed by {P} on behalf of {P}
I'm taking {G} to the appointment today
{G} rang twice yesterday and nobody picked up
hi, I'm calling on behalf of {P}
{S} has cancelled the physio session
that broken pot is Mrs {S}'s not mine
can you add {G} to the Christmas do?
what time does {G} finish today?
if you see {G} tell them I've got the keys
the card is in the name of {P} and it's been declined
receipt made out to {P} please
two memberships, one for {P} and one for {G}
let {G} know the sofa is coming Thursday
ok I'll ask {G}
I, {P}, wish to cancel my contract with immediate effect
please send the quote to Mr {S}
does Dr {S} do Fridays?
see you tomorrow, {G}
{G}? {G}? please reply
the youngest at home, {G}, has just turned six
there's also {G} in the same class
the driver left it with someone called {S}
I want to close the account for {P}
the cheque is from {P}
{P}
tell {G} the meeting's off
writing about {P}, admitted to hospital last week
is Mr {S} in on Saturdays?
any space come up for {G}?
"""),
    "address": lines("""
I live at {A}
my address is {A}
please send it to {A} thanks
delivery is to {A}
we've moved, we're at {A} now
Billing address: {A}
there's a water leak at {A}
could someone come to {A} tomorrow?
{A}
here's the new address {A} so you can update it
tracking says delivered but nothing arrived at {A}
I'm {P} and I live at {A}
ship to {P}, {A}
the buzzer says {S}, it's {A}
Mrs {S} has moved to {A}
you can collect from {A} after 6
the lift at {A} is broken again
I'm registered at {A} but staying elsewhere this month
can the plumber call at {A} between 9 and 12?
please post the new card to {A}
my office is at {A}
I need to change my address to {A}
there's a van blocking the drive at {A}
order 3 needs to go to {A}
{G} needs a home visit at {A}
my usual surgery is the one at {A}
the boiler to be serviced is at {A}
sorry, the right address is {A} not the old one
meet you outside {A}
ring twice please, {A}
a fine turned up at {A} but I don't live there now
please use {A} on the invoice
documents to be sent to {P}, {A}
I've booked a bulky waste pickup for {A}
residents at {A}, stairwell B lights are out
the property at {A} is the one on the mortgage
can you mail a paper statement to {A}?
cab for 6am from {A} please
flowers to {A} before noon
at {A} the porter is only there mornings
"""),
    "trap": lines("""
Will you be open on Monday?
May I change the delivery slot?
I hope it gets here before the weekend
Grace period ends on Friday apparently
Mark it as urgent please
The rose bushes need pruning
The bill seems far too high
What a joy that was to sort out
The jack for the headphones is broken
The iris scan at the gate failed
I'm a baker so early deliveries are fine
The brown one is out of stock
Can I get it in green instead?
The hill is icy so drive carefully
We need more wood for the stove
I'm too young for the senior discount
King size or double?
Do you cook the ribs on site?
Page two of the form won't load
There's a bird stuck in the loft
The road is closed until noon
The lane behind the shops is flooded
I'm on my way, just stuck in traffic
Station parking is full again
Close the gate on your way out
The drive needs resurfacing
In April the lease runs out
August is impossible for us
Are you open over Easter?
Do you deliver on Boxing Day?
Ramadan starts earlier this year
Diwali orders need to be in by Monday
Thanksgiving week we're away
I have Crohn's disease so no gluten
Is there a clinic for Parkinson's?
My asthma has been worse lately
Type 2 diabetes runs in the family
The shingles jab, can I book it?
The site manager hasn't been round
The caretaker retires in June
HR are on holiday this week
We're hiring a part time cashier
The new branch manager starts Monday
My Dyson has lost suction
The Kindle won't charge
Excel crashes every time I save
I got it from Tesco last week
The Henry hoover is making a noise
Teams has no sound again
I drive a Ford Focus
The Alexa keeps dropping off the wifi
Marmite is on offer apparently
My Fitbit stopped syncing
The total is 1,250 in three instalments
There's 12.50 missing from the refund
I've already paid a 300 deposit
The charge went up 4 percent
The door code doesn't work
Order 48 still shows as open
It's 30 quid cheaper online
Two margheritas to take away please
The mayor is opening the new library
Our hopes of finishing Friday are slim
The doctor will see you now, apparently
The penny finally dropped
Cash or card at the till?
Can I speak to a supervisor?
The chemist is shut for lunch
The May bank holiday falls late
The green bin wasn't emptied
"""),
    "plain": lines("""
Morning, what time do you open?
My parcel still hasn't arrived
Could you send me a quote?
Thanks so much, you've been great
I ordered the wrong size, can I swap?
The invoice won't open
I need an urgent appointment
I can't log in
My password has expired
The heating hasn't come on since this morning
Ok perfect, see you then
Sorry to bother you on a Sunday
How much is express delivery?
I've got a temperature of 38.5
I'd like to cancel my subscription
My payment was declined
Can you ring me after 5?
The cash machine kept my card
Any space on Saturday?
Here's a photo of the damage
I've lost the receipt
Does the form need a wet signature?
The water in the cellar has risen again
I don't understand this line on the statement
Is the night shift confirmed?
I want the double charge refunded
Is my prescription ready?
The item arrived broken
When does the sale start?
Never mind, sorted it myself
Can I pay on delivery?
The line drops every five minutes
There's a part missing from the box
Do I need to bring ID?
The gate has been left open since yesterday
Are you open at lunchtime?
I need a fit note
I can't find the order confirmation
Can you let me know today?
All good, cheers
"""),
    "city": lines("""
Do you deliver to Leeds?
I'm in Bristol tomorrow for work
Is the Sheffield shop still open?
How long does the courier take from York?
Is there a service centre in Austin?
The train to Norwich is delayed
It's snowing in Madison
Back from Portland on Thursday
The Coventry branch isn't answering
We're relocating to Tucson next month
"""),
}, "measure": {
    "common": "Sarah|Christopher|Amy|Robert|Lucy|Jonathan|Katie|Stephen|Nicole|William|Holly|Anthony|Stephanie|Benjamin|Abigail|Samuel|Natalie|Gareth|Heather|Aaron|Gemma|Patrick|Michelle|Scott|Kirsty",
    "word": "Violet|Frank|Art|Dawn|Penny|Sky|Hunter|Chase|Daisy|Victor",
    "foreign": "Krzysztof|Magdalena|Sanjay|Deepika|Bilal|Sadia|Ionut|Emeka|Adaeze|Mateus|Guadalupe|Xiu Ying|Minh Anh|Tendai|Yonas",
    "short": "Chris|Steph|Ben|Nat|Matt|Jen|Rob|Abi|Nick|Ash",
    "s_common": "Wilson|Anderson|Hall|Allen|Scott|Phillips|Mitchell|Campbell|Parker|Collins|Murphy|Richardson|Shaw|Griffiths|Pearson|Chapman|Holmes|Mills|Palmer|Hopkins|Lawson|Sutton|Fletcher|Dawson|Barker|Whitehead|Peterson|Reynolds|Hamilton|Gibson",
    "s_word": "Fox|Stone|Bell|Ward|Marsh|Field|Potter|Rivers|Long|Rich",
    "s_foreign": "Nowak|Sharma|Hussain|Ionescu|Eze|Fernandes|Li|Tran|Chowdhury|Gonzalez",
    "s_particle": "O'Brien|MacDonald|Hughes-Ellis|Van Wyk|St John",
    "famous": "Gordon Ramsay|Amy Winehouse|Scott Mills|Benjamin Franklin|Sarah Ferguson|Anthony Hopkins|Lucy Liu|Christopher Nolan|Michelle Williams|Gemma Collins|Patrick Stewart|Heather Mills|William Shakespeare|Robert Peston|Aaron Ramsey|Holly Willoughby|Kirsty Gallacher|Frank Lampard|Matt Lucas|Rob Brydon|Ben Stokes|Chris Evans|Nick Knowles|Jen Hopkins|Stephen Hawking|Samuel Peterson|William Hague|Anthony Stokes|Frank Bruno|Penny Marshall|Amy Adams|Scott Parker|Robert Peel|Jonathan Ross|Katie Price|Chase Rice|Victor Lewis|Art Garfunkel|Christopher Lee|Stephen Fry|Michelle Keegan|Anthony Mitchell|Lucy Lawless|Nicole Richie|Benjamin Button|Abigail Spencer|Patrick Kielty|Robert Palmer|Jonathan Wilson",
    "regions": [{
        "streets": "London Road|School Lane|Manor Road|Windsor Avenue|Bridge Street|Springfield Gardens|Primrose Hill|Beech Close|Willow Walk|Castle Mews|Grange Road|Larch Drive|St Mary's Street|Cobbler's Yard|Coronation Terrace",
        "cities": "Manchester:M## #??|Nottingham:NG# #??|Reading:RG# #??|Cardiff:CF## #??|Glasgow:G## #??|Plymouth:PL# #??|Derby:DE## #??|Ipswich:IP# #??|Preston:PR# #??|Stoke-on-Trent:ST# #??",
        "numbers": "{n}|{n}|{n}|{n}|{n}c|Flat 5, {n}|Unit {n}",
        "layouts": "{n} {s}, {c} {z}|{n} {s}, {c} {z}|{n} {s}, {c}|{n} {s} {c}|{n} {s}|{n} {s}, {z}|{s}, {c} {z}|{n} {s}, {c}, {z}",
        "abbrev": "Street=St|Road=Rd|Lane=Ln|Drive=Dr|Avenue=Ave",
    }, {
        "streets": "Elm Street|Lincoln Avenue|Jefferson Road|Aspen Way|Ridgewood Drive|Chestnut Boulevard|Meadowbrook Lane|Monroe Street|Prairie View Court|Harbor Road|Sycamore Avenue|Valley Forge Drive|Juniper Loop|5th Avenue|North Main Street",
        "cities": "Denver, CO:802##|Tampa, FL:336##|Omaha, NE:681##|Fresno, CA:937##|Dayton, OH:454##|Spokane, WA:992##|Lexington, KY:405##|Provo, UT:846##|Macon, GA:312##|Ann Arbor, MI:481##",
        "numbers": "{n}|{n}0|{n}7|2{n}4|{n}, Apt 2A|{n}, Suite 300",
        "layouts": "{n} {s}, {c} {z}|{n} {s}, {c} {z}|{n} {s}, {c}|{n} {s}|{n} {s} {c} {z}|{n} {s}, {z}|{s}, {c}",
        "abbrev": "Street=St|Avenue=Ave|Boulevard=Blvd|Drive=Dr|Court=Ct|Road=Rd|Lane=Ln",
    }],
    "person": lines("""
hello, {P} here, I've got a query about my last bill
just to introduce myself, I'm {P}, the new tenant upstairs
has {G} sent you the photos yet?
I handed it to {G} on Friday
it's {G}, I can't get through on the phone
10 o'clock appointment, name of {S}
I'd like to reserve a table for {P}
are the bloods back for {P}?
Dear Dr {S}, please find my results attached
doctor it's about {G}, the cough went on all night
Mr {S} promised me the figures
{G} is off school today, we need a note
I'll come instead of {G}
{G} and {G} are both doing the course
I live with Mr {S}
dear property manager, {S} family here, damp in the bathroom again
the {S} lot upstairs have left bikes on the landing
have you recorded the payment from {P}?
forwarding you the ID for {P}
requesting Thursday afternoon off. {P}
oi {G} can you cover Sunday?
{G} sorry, ten minutes away
happy birthday {G}!
compliments to {G} on the deli counter
the tax was paid by {P}
the mortgage is joint between {P} and {P}
my cousin {G} already banks with you
my flatmate {G} is picking up the phone for me
Full name: {P}
member: {P}
where are we with the claim for {P}?
last time {G} dealt with me
could you put me on to Ms {S}?
the plumber, a Mr {S}, didn't show
{S} at number 2, stair light's gone
the timesheet for {P} is missing Saturday
the pass for {P} won't open the door
I did {G}'s shift, please tell the office
have you got {G} with you?
back again, {G} x
{G}'s bike is still in the hallway
I, {P}, authorise {P} to collect on my behalf
taking {G} to the paediatrician at 5
{G} explained it all on the phone yesterday
messaging for {P} who doesn't do WhatsApp
{S} needs to cancel the hygienist
the recorded delivery was for {S}
add {G} to the lunch list
how late is {G} in the shop?
if {G} pops in give them the envelope
the policy is in {P}'s name but I pay it
invoice to {P} please
two sign-ups: {P} and {G}
can someone tell {G} the glasses are ready?
right, I'll check with {G} and confirm
{P} requesting a copy of the agreement
quote to be addressed to Mr {S}
is Professor {S} holding online office hours?
kind regards, {P}
{G}!! the oven's smoking
we've also got little {G}, aged two
usually {G} drops me at the gym
the delivery rider asked for someone called {S}
please close the account for {P}, deceased
{P} filled in the form
{P} present
tell {G} not to wait up
for health reasons {P} can't get to the counter
is surveyor {S} on site today?
still a place for {G} on the holiday club?
"""),
    "address": lines("""
I'm at {A}
shipping address is {A}
just send it over to {A}
groceries go to {A}, third floor
we moved house to {A}
Home address: {A}
smell of gas at {A}
when can you get out to {A}?
address {A}
please update your records to {A}
the courier can't find the doorbell at {A}
my name's {P}, living at {A}
make it out to {P} - {A}
the name on the door is {S}, {A}
the {S} household at {A} want a copy of the accounts
I'll leave the key with the neighbours, {A}
front door at {A} won't shut
the address for the home check is {A}
need an electrician at {A} asap
will the new debit card come to {A}?
I work at {A} so I can collect at lunch
new address: {A}
someone's dumped rubbish bags outside {A}
can you collect the return from {A}?
{G} needs the district nurse at {A}
is the late chemist the one at {A}?
roof leaking in the block at {A}
note the correct number is {A}
pick me up from {A}
leave it with the concierge at {A}
the parking ticket shows {A}, which is wrong
receipt details: {P}, {A}
recorded letter to {P} care of {A}
the kitchen fitting is at {A}, right?
residents' meeting at {A} at 7
the house to be insured is {A}
please send the cheque book to {A}
patient transport at 8 from {A}
cake to be dropped at {A} for 4pm
no water at {A} for two hours
"""),
    "trap": lines("""
The violet one looks nicer
To be frank, the service was slow
The art supplies came damaged
We'll be there at dawn
Not a penny more than agreed
The sky subscription doubled
Are you a hunter fan? wellies are on sale
Don't chase me for it, I paid
The daisy pattern mugs are lovely
The victor gets the hamper
The fox got into the bins again
There's a stone chip on the windscreen
The bell at reception doesn't ring
Which ward is visiting at 3?
The garden turns into a marsh when it rains
There's a field behind the car park
Harry Potter night at the library is full
Rivers are high, expect delays
It's been a long week
The rich tea biscuits are gone
The close is being resurfaced
The avenue of trees looks amazing
Parking on the street is restricted
The new course starts in March
In January my card expires
September works better for us
Is it closed for the bank holiday?
Hanukkah hampers, do you do them?
Eid is next week so we'll be away
Lent has started so no chocolate for me
Black Friday prices apply online?
My gran's Alzheimer's is getting worse
I have Hashimoto's
The coeliac test came back positive
Is glandular fever still catching?
My blood pressure is 140 over 90
The practice nurse was lovely
The bookkeeper closed the accounts
They're advertising for a payroll clerk
The branch director sees people by appointment
The lollipop man retires this summer
Sainsbury's sent the wrong substitute
My Vax carpet washer leaks
The Epson printer won't connect
My Ninja air fryer shows an error
I wanted the North Face jacket in medium
The Corsa drinks petrol
PowerPoint won't open the file
Zoom keeps kicking me out
My inbox is full
The Monzo app won't send the code
Jaffa Cakes are two for one
It came to 45.90 altogether
The catch-up bill is 212 pounds
That's 3 payments of 150
The rate is 3.2 percent
Energy rating B
The contract runs for 24 months
Size 12 comes up small
The flight leaves at 6.40
My pay is 80 short this month
The card reader won't print
Do I need a 16 dollar money order?
The chase for payment letters can stop now
Halloween costumes back in yet?
Advent calendars in stock?
Do you deliver on Christmas Eve?
The vicar's collection is on Sunday
The penny sweets are sold out
Dawn chorus woke the whole house
"""),
    "plain": lines("""
Hi, are you open Sundays?
Delivery is three days late
Can I have the latest brochure?
Thank you for your patience
That isn't the colour I ordered
I never got the confirmation email
Could I bring the appointment forward?
The website just shows a blank page
I've forgotten my username
The radiators are stone cold
That's absolutely fine
Apologies for the hour
How long does a refund take?
My back is killing me
I want to close my account
I've been charged twice
Call me back whenever you can
The ATM isn't giving out cash
Is there anything free Friday evening?
Sending you a screenshot
Does the warranty cover the screen?
Should I bring the originals?
The garage has flooded
The tariff changed without notice
I'm on the early shift tomorrow
Please reverse the amount
Does the medicine need ordering?
The packet was already open
When do wages go in?
Don't worry, I've done it
Do you take cash?
No wifi in the bedroom
The screws are missing
Do I need a prescription for that?
The hall light stays on all night
Do you stay open all day?
I need a letter for my employer
I've closed the ticket online
Waiting to hear from you
Brilliant, thanks for everything
"""),
    "city": lines("""
Have you got a store in Manchester?
Off to Cardiff on Saturday morning
Can I collect same day in Glasgow?
The Derby office is closed
On my way back from Denver
Bus strike in Nottingham today
The supplier in Omaha isn't replying
How much to post to Tampa?
My colleague from Ipswich arrives Monday
Any engineers near Plymouth?
"""),
}}
