package diagnosis

import (
	_ "embed"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

/* ─────────────────────────────────────────────────────────
 * WOULD THIS SITE DO ITS JOB FOR THE PERSON WHO LANDS ON IT?
 *   kind      what the site is, from several signs, with the signs shown.
 *             The owner can say it is something else: the answer for every
 *             other kind is worked out too
 *   first     what the opening words say: what is it, who is it for, what
 *             next. Each answer quotes the page or says it isn't there
 *   flaws     what stands between a visitor and the site's one job, most
 *             important first
 *
 *   Rules that keep it honest:
 *   - everything is decided by code from what arrived. No model writes or
 *     judges anything here
 *   - "we found no X" is only said after looking on every page we read,
 *     and says how many that was
 *   - a page we couldn't read is never judged
 *   - words are only judged in English. Other languages get the checks
 *     that don't need them
 * ───────────────────────────────────────────────────────── */

//go:embed goals.en.yaml
var goalsYAML []byte

type kindCopy struct{ Name, Job, Reader, Ask string }

// Purpose is what the site is there to do, and how it does
type Purpose struct {
	Kind    string           `json:"kind"` // "" = we can't tell
	Sure    bool             `json:"sure"`
	Chosen  bool             `json:"chosen,omitempty"` // the owner said so
	Wants   string           `json:"wants,omitempty"`  // their own words for it
	Because []string         `json:"because"`
	Kinds   []GoalKind       `json:"kinds"`
	First   []FirstWord      `json:"first"`
	Opening string           `json:"opening,omitempty"` // the first words a person meets
	Read    int              `json:"read"`
	Found   []Issue          `json:"found"` // every finding, once
	Flaws   map[string][]int `json:"flaws"` // which of them count for each kind, most important first
	Tabs    []string         `json:"tabs,omitempty"`
	// Asks is what people want to know on each kind of site, and whether the pages say
	Asks map[string][]Asked `json:"asks,omitempty"`
}

func (g *Purpose) keep(kind string, is []Issue) {
	g.Flaws[kind] = []int{}
next:
	for _, i := range is {
		for n, f := range g.Found {
			if f.ID == i.ID && f.Text == i.Text && f.Why == i.Why {
				g.Flaws[kind] = append(g.Flaws[kind], n)
				continue next
			}
		}
		g.Flaws[kind] = append(g.Flaws[kind], len(g.Found))
		g.Found = append(g.Found, i)
	}
}

// Of is what stands in the way of one kind of site
func (g *Purpose) Of(kind string) []Issue {
	if g == nil {
		return nil
	}
	var out []Issue
	for _, n := range g.Flaws[kind] {
		out = append(out, g.Found[n])
	}
	return out
}

// flaws are the ones for the kind we are sure of; unsure, only what is true of any site
func (g *Purpose) flaws() []Issue {
	if g == nil {
		return nil
	}
	if !g.Sure {
		return g.Of("")
	}
	return g.Of(g.Kind)
}

type GoalKind struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Job   string   `json:"job"`
	Ask   string   `json:"ask"`
	Words []string `json:"words,omitempty"` // what people call this job, for a goal in their own words
}

// FirstWord is one of the three questions a visitor has before anything else
type FirstWord struct {
	ID     string   `json:"id"`     // what | who | next
	Answer string   `json:"answer"` // yes | title (only its title says it) | no | unsure
	Quote  string   `json:"quote,omitempty"`
	Own    *OwnLine `json:"own,omitempty"` // what: a line of theirs that does say it, from elsewhere on the site
}

var kindOrder = []string{"portfolio", "studio", "software", "app", "store", "local", "blog", "nonprofit", "event", "prelaunch", "linkhub", "personal"}

func init() {
	en.Kinds = map[string]kindCopy{}
	for _, y := range [][]byte{goalsYAML, catalogueYAML} {
		w := mustWords(y)
		for id, c := range w.Issues {
			en.Issues[id] = c
		}
		for k, c := range w.Kinds {
			en.Kinds[k] = c
		}
	}
}

/* ── the signs ── */

var (
	makerRe   = regexp.MustCompile(`(?i)\b(designer|developer|photographer|illustrator|engineer|animator|videographer|film ?maker|architect|copywriter|writer|artist|stylist|art director|creative director|freelancer)s?\b`)
	designRe  = regexp.MustCompile(`(?i)\b(product|web|graphic|brand|interaction|ui|ux|motion|visual) (& |and )?(design|engineer|develop)`)
	firstRe   = regexp.MustCompile(`(?i)\b(i am|i['’]m|i (design|build|make|help|work|create|shoot|write|care|teach|helped|worked)|i['’]ve (worked|helped|built|designed|developed|been)|my (work|name|portfolio|projects)|about me|hire me|work with me)\b`)
	workRe    = regexp.MustCompile(`(?i)^(selected |recent |featured |latest |my |our |case )?(works?|projects?|portfolio|case stud(y|ies)|studies)$`)
	weRe      = regexp.MustCompile(`(?i)\b(our (clients|work|services|team)|we work with|how we help|we['’]re an? |we (design|build|help|create|partner|make|solve)|we['’]ve (helped|worked|built)|(design|creative|digital|branding|marketing|development|web|innovation) (agency|studio|consultancy)|agency)\b`)
	softRe    = regexp.MustCompile(`(?i)\b(software|platform|saas|api|dashboard|workspace|cloud|deploy(ing)?|open source|ai (agent|assistant|tool)|tool (for|with)|(screen|call|meeting) recorder|(chrome|browser) extension|app for|crm|analytics|workflows?|automations?)\b`)
	signupRe  = regexp.MustCompile(`(?i)\b(sign ?up|get started|start (free|now|building|your|a )|try (it |for )?(free|now)?|create (an |your )?account|free trial|book (a )?(demo|call)|get (a )?demo|request (a )?(demo|access)|join (the )?(waitlist|beta)|early access|start for free|get \w+ (for )?free)\b`)
	loginRe   = regexp.MustCompile(`(?i)^(log ?in|sign ?in|dashboard|open app|my account)$`)
	priceNav  = regexp.MustCompile(`(?i)^(pricing|prices|plans|plans (&|and) pricing|rates|fees|packages|tickets)$`)
	pricePath = regexp.MustCompile(`(?i)/(pricing|prices|plans|rates|fees|packages|tickets)(/|$)`)
	moneyRe   = regexp.MustCompile(`(?i)(?:[$€£₦¥₹₵]|\b(?:usd|eur|gbp|ngn|kes|ghs|zar|inr)\b|\br) ?\d[\d,.]*|\d[\d,.]* ?(?:€|£|kr\b|usd\b|eur\b|ngn\b)`)
	cartRe    = regexp.MustCompile(`(?i)\b(add to (cart|bag|basket)|shopping (cart|bag)|view cart|checkout|buy now|shop (now|all))\b|^(cart|bag|basket)( ?\(?\d+\)?)?$`)
	returnsRe = regexp.MustCompile(`(?i)\b(shipping|delivery|deliveries|returns?|refunds?|exchanges?)\b`)
	placeRe   = regexp.MustCompile(`(?i)\b(opening hours|open (daily|today|until)|book (a |your )?(table|appointment|visit)|reservations?|reserve|get directions|directions|find us|visit us|our menu|walk[- ]ins?|order online)\b`)
	hoursRe   = regexp.MustCompile(`(?i)\b(opening (hours|times)|business hours|hours of operation|open (daily|24)|(mon|tue|wed|thu|fri|sat|sun)[a-z]*\b.{0,40}\d{1,2}([:.]\d{2})? ?(am|pm|h)?|\d{1,2}([:.]\d{2})? ?(am|pm) ?(-|–|to) ?\d{1,2}([:.]\d{2})? ?(am|pm))`)
	streetRe  = regexp.MustCompile(`(?i)\b\d{1,5}[a-z]?,? [\p{L}'’. ]{2,40}\b(street|st|road|rd|avenue|ave|lane|ln|drive|dr|boulevard|blvd|way|close|crescent|square|plaza|highway|hwy)\b`)
	foodRe    = regexp.MustCompile(`(?i)\b(restaurant|cafe|café|bakery|bar|bistro|pizzeria|salon|barber|spa|clinic|dentist|gym|hotel|motel|resort|marina|museum|plumb(er|ing)|electrician|garage|florist|law firm)\b`)
	storeRe   = regexp.MustCompile(`(?i)(apps\.apple\.com|itunes\.apple\.com|play\.google\.com/store|testflight\.apple\.com)`)
	appRe     = regexp.MustCompile(`(?i)\b(iphone|ipad|android|ios|mobile) (app|game|camera)\b|\bapps? for (mac|iphone|ipad|ios|android)\b|\bget it on the app store\b|\bthe (only|#1) app\b|\bdownload (the |our )?app\b|\bapp store\b|\bgoogle play\b`)
	giveRe    = regexp.MustCompile(`(?i)\b(donate|donation|ways to give|give (now|today|monthly)|make a gift|support (us|our work)|sponsor a)\b`)
	causeRe   = regexp.MustCompile(`(?i)\b(charity|non-?profit|registered charity|501\(c\)|ngo|foundation|volunteer|conservation|our mission|fundrais)`)
	postRe    = regexp.MustCompile(`(?i)\b(min(ute)? read|read more|latest (posts|articles|stories)|all posts|posted (on|by)|newsletter)\b`)
	blogNav   = regexp.MustCompile(`(?i)^(blog|articles|posts|essays|writing|notes|journal|news|archive)$`)
	postPath  = regexp.MustCompile(`(?i)^/(blog|posts?|articles?|essays?|notes|writing|news|p|journal|stories)/[^/]+|^/20\d\d/`)
	// what a site calls itself, in its title or the line under it
	blogSays  = regexp.MustCompile(`(?i)\b((we)?blog|substack|newsletter|essays|links and commentary|(articles|writing|tutorials|stories|posts) (and|&|on|about|by|from|for)|(articles|notes) )\b`)
	blogWord  = regexp.MustCompile(`(?i)\b(weblog|(a|an|personal|illustrated|my|[’']s) blog|blog (by|on|about)|substack (publication|newsletter))\b`)
	dayRe     = regexp.MustCompile(`(?i)\b((jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\.? \d{1,2}(st|nd|rd|th)?,? 20\d\d|\d{1,2}(st|nd|rd|th)? (jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\.?,? 20\d\d|20\d\d-\d\d-\d\d)\b|^\d\d/\d\d `)
	readOn    = regexp.MustCompile(`(?i)^\W*(read more|continue reading|keep reading|read (the )?(post|article|essay|story))\b`)
	workPath  = regexp.MustCompile(`(?i)/(works?|projects?|portfolio|case-stud(y|ies)|clients)/[^/]+`)
	goodsPath = regexp.MustCompile(`(?i)^/([a-z]{2}(-[a-z]{2})?/)?(products?|collections?|shop)/[^/]+`)
	shopFor   = regexp.MustCompile(`(?i)^\W*shop \w+`)
	onDevice  = regexp.MustCompile(`(?i)\bfor (iphone|ipad|ios|android|mac)\b`)
	weOur     = regexp.MustCompile(`(?i)\b(we|our|we['’](re|ve))\b`)
	nameRe    = regexp.MustCompile(`^\p{Lu}[\p{L}'’]+( \p{Lu}\.?)?( \p{Lu}[\p{L}'’]+){1,2}$`)
	// the same signs in Spanish, Portuguese, French, German and Italian. Only to tell what a site is
	// for: no word in these languages is judged
	giveAbroad   = regexp.MustCompile(`(?i)^\W*(dona(r|te)?( ahora| aquí| agora| ora)?|donaciones|haz (una|tu) donación|quiero (donar|ser (socio|voluntari).*)|doe( agora)?|doações|faça uma doação|quero doar|faire un don|je donne|(jetzt )?spenden|dona ora|sostienici)\W*$`)
	cartAbroad   = regexp.MustCompile(`(?i)\b((añadir|agregar) al carrito|ver (el )?carrito|mi carrito|adicionar (ao|à) (carrinho|sacola)|(meu|ver) carrinho|minha sacola|ajouter au panier|(mon|voir le) panier|in den warenkorb|zum warenkorb|aggiungi al carrello|go to cart)\b|^(carrito|carrinho|sacola|panier|warenkorb|carrello)( ?\(?\d+\)?)?$`)
	tableAbroad  = regexp.MustCompile(`(?i)^\W*((haz tu |hacer (una )?)?reserv(a|as|ar|aciones|e)( (aquí|ahora|mesa|una mesa|tu mesa|online|agora|sua mesa))?|réserver( une table)?|réservations?|(tisch )?reservier(en|ung)|prenota( un tavolo| ora)?|prenotazioni)\W*$`)
	loginAbroad  = regexp.MustCompile(`(?i)^(entrar|iniciar sesión|inicia sesión|ingresar|acceder|fazer login|acessar( conta)?|minha conta|mi cuenta|(se )?connexion|se connecter|anmelden|einloggen|accedi)$`)
	signupAbroad = regexp.MustCompile(`(?i)\b((crea|crear|abre|abrir) (tu |una |mi )?cuenta|regístrate|(prueba|pruébalo) gratis|empieza gratis|(crie|abra|criar|abrir) (sua |uma |minha )?conta|cadastre-se|(teste|testar) grátis|comece (o teste grátis|agora|grátis)|essai gratuit|essayer gratuitement|créer (un|mon) compte|kostenlos (testen|starten)|prova gratis|registrati)\b`)
	priceAbroad  = regexp.MustCompile(`(?i)^(precios|planes( y precios)?|tarifas|preços|planos( e preços)?|tarifs|preise|prezzi)$`)
	placeAbroad  = regexp.MustCompile(`(?i)\b(restaurante|ristorante|trattoria|osteria|panadería|padaria|pastelería|confeitaria|peluquería|cabeleireiro|clínica|consultorio|pousada|hôtel|boulangerie|friseur|bäckerei|gasthaus|zahnarzt)\b`)
	causeAbroad  = regexp.MustCompile(`(?i)\b(sin fines de lucro|sem fins lucrativos|ong|voluntari(os|as|ado)|voluntári(os|as|ado)|fundación|fundação|but non lucratif|gemeinnützig\w*|senza scopo di lucro|onlus)\b`)

	calls = map[string]*regexp.Regexp{
		"studio":    regexp.MustCompile(`(?i)\b(design|branding|brand|creative|digital|innovation|advertising|marketing|web|product|strategy|architecture|animation)( (and|&) [a-z]+)? (firm|agency|studio|consultancy|practice|bureau)\b|\bstudio$`),
		"store":     regexp.MustCompile(`(?i)\b(online (store|shop(ping)?)|shop (online|natural|the|our|for|all|men|women)|buy [a-z' ]{2,30} online|free (shipping|delivery|returns)|official (store|shop|online))\b`),
		"event":     regexp.MustCompile(`(?i)\b((is|:|·|-|–|,) ?(a|an|the)( [a-z-]+){0,4} (conference|festival|summit|hackathon|expo|meetup)|(conference|festival|summit) (for|about|in|on)\b|(music|film|arts|tech|design|web|developer) (conference|festival|summit)|events? for|[a-z-]+ events?, held)\b`),
		"blog":      regexp.MustCompile(`(?i)\b(non-?profit publication|publication (covering|about|for)|reporting|news and (analysis|opinion|stories)|news,|breaking news|latest news|magazine|newsroom)\b`),
		"nonprofit": regexp.MustCompile(`(?i)\b(a|an|the|registered|international|independent|global) ([a-z-]+ ){0,2}(charity|non-?profit (organi[sz]ation|that|working)|ngo|humanitarian organi[sz]ation)\b`),
		"software":  regexp.MustCompile(`(?i)\b(software for|[a-z]+ software|saas|all-in-one (platform|tool)|platform (for|that|to)|plataforma (de|para|en)|api for|infrastructure for|(payments?|payment|fintech|financial services|technology) (and [a-z]+ )?(company|infrastructure|platform|solution)|accept payments)\b`),
		"app":       regexp.MustCompile(`(?i)\b((the|an?) ([a-z#0-9-]+ ){0,3}app (for|that|to)|[a-z]+ app for (iphone|ios|android))\b`),
		"local":     regexp.MustCompile(`(?i)\b(restaurant|steakhouse|boutique hotel|hotel|bakery|hair salon|barbershop|dental (clinic|practice)|brasserie|bistro) (in|and bar|&|at|on)\b`),
	}
	joinEnd   = regexp.MustCompile(`(?i) (in|and bar|&|at|on|for|that|to|about|de|para|en)$`)
	iAm       = regexp.MustCompile(`(?i)\bi(['’]m| am) (an? )?([\p{L}-]+,? ){0,4}(designer|developer|engineer|photographer|illustrator|writer|artist|animator|architect)\b`)
	moneyWork = regexp.MustCompile(`(?i)\b(invest(ing|ments?)?|savings?|digital bank|bank(ing)?|payments?|wallet|loans?|trading|(send|transfer|move) money|crypto|fintech|credit)\b`)

	shelves  = regexp.MustCompile(`^(new( arrivals?| in| releases?)|best ?-?sellers?|sale|outlet|gift ?cards?|(wo)?men('s)?|shop all|track (my |your )?order|store locator|stockists|size guide|wish ?list|(shipping|delivery)( (&|and) returns)?|returns( (&|and) exchanges)?)$`)
	manuals  = regexp.MustCompile(`^(docs|documentation|api( reference| docs)?|integrations|change ?log|developers?|developer docs|customers|solutions|use cases|features|status|for (teams|developers|startups|business(es)?)|contact sales)$`)
	causes   = regexp.MustCompile(`^(our impact|impact|get involved|volunteer|where we work|annual reports?|ways to give|our (programme?s|work|mission|partners|donors|story)|programme?s|fundraise|take action|become a (volunteer|donor|member))$`)
	desks    = regexp.MustCompile(`^(politics|business|entertainment|lifestyle|tech(nology)?|opinions?|sports?|culture|music|fashion|funding|start-?ups?|markets|economy|world|news|health|interviews|features|reviews|videos?|science)$`)
	tables   = regexp.MustCompile(`^(our menus?|menus|(food|drinks?|lunch|dinner|brunch|tasting|wine) (menu|list)|private (dining|events?|hire)|à la carte|tasting menu|gift vouchers|rooms( (&|and) suites)?)$`)
	stage    = regexp.MustCompile(`^(speakers|line-?up|(buy |get )?tickets|schedule|agenda|stage program(me)?|side events|submit (your|a) talk|call for (papers|speakers))$`)
	services = regexp.MustCompile(`^(our )?(services|capabilities|expertise|what we do)$`)

	cartSure  = regexp.MustCompile(`(?i)\b(add to (cart|bag|basket)|shopping (cart|bag)|view cart|go to cart)\b|^(cart|bag|basket)( ?\(?\d+\)?)?$`)
	aBlog     = regexp.MustCompile(`(?i)\b(welcome to my blog|is an? ([a-z]+ ){0,3}blog\b)`)
	pressRe   = regexp.MustCompile(`(?i)\b(magazine|podcast|news (site|website|platform)|newspaper|(latest|breaking|daily|business|tech|celebrity|entertainment) news|stories about|independent (media|journalism|publisher)|digital publication|journalism)\b`)
	toolRe    = regexp.MustCompile(`(?i)\b(apps?|player|software|platform for|tool|host(ing)?|builder|agency|studio|store|shop)\b`)
	episodes  = regexp.MustCompile(`(?i)^(all |latest )?episodes$`)
	ownSite   = regexp.MustCompile(`(?i)\b(the )?(personal|portfolio) (web ?)?site\b`)
	anApp     = regexp.MustCompile(`(?i)\bapp\b`)
	getAppRe  = regexp.MustCompile(`(?i)\b(get|download) (the app|it on the app store|on the app store)\b|^(ios|mac) app store$|^download .{0,24}\bfor (ios|iphone|ipad|mac|android)\b`)
	titleEnd  = regexp.MustCompile(`\s*[,|:•·–—-]\s+|\s+[|–—-]`)
	followRe  = regexp.MustCompile(`(?i)\b(subscribe|newsletter|rss|follow (me|us)|get (new|the) posts|join .{0,20}readers)\b`)
	contactRe = regexp.MustCompile(`(?i)\b(contact|get in touch|say (hi|hello)|let['’]?s (talk|chat|work)|reach (me|us|out)|email (me|us)|message (me|us)|hire (me|us)|work with (me|us)|book (a |an )?(call|chat|intro)|start a project|enquir|inquir|copy (my )?email|available for)`)
	vouchRe   = regexp.MustCompile(`(?i)\b(testimonials?|reviews?|trusted by|loved by|used by|customers? (say|stories|love)|what (people|customers|clients|users|our|they) .{0,20}say|case stud|success stor|rated \d|\d(\.\d)? ?(/ ?5|stars)|\d[\d,.]*[k+]* ?\+? (customers|users|teams|companies|businesses|downloads|developers|happy|clients)|as (seen|featured) (in|on)|backed by|join (over )?\d)`)
	feedNav   = regexp.MustCompile(`(?i)^(rss( feed)?|newsletter|subscribe|feed|atom)$`)
	// a page put in front of the site to keep robots out: not the site's own words
	wallRe     = regexp.MustCompile(`(?i)^\W*(client challenge|just a moment|attention required|access denied|checking your browser|verify(ing)? (that )?you are (a )?human|robot or human|are you a robot|security check(point)?|pardon our interruption|one moment,? please)\b`)
	menuRe     = regexp.MustCompile(`(?i)\bmenu\b`)
	yearRe     = regexp.MustCompile(`(?i)(?:©|\(c\)|copyright)\D{0,12}(?:20\d\d ?[-–—] ?)?(20\d\d)`)
	fillerRe   = regexp.MustCompile(`(?i)\b(lorem ipsum dolor|your (text|content|title|heading) (goes )?here|add (your|a) (text|title|heading|subheading) here|click (here )?to (edit|add) (your |the |this )?(text|title|heading|content)|just another wordpress site|this is your first post|sample page|example product|project title|page under construction|(site|website|page) (is )?(currently )?under construction|insert (text|image|title) here|votre texte ici|ajoutez (votre|du) texte ici|(seu|o seu) texto aqui|(ihr|dein) text hier|(il tuo|inserisci il) testo qui|(jouw|uw) tekst hier)\b|\b(tu|su) texto aqu[ií]`)
	waitingRe  = regexp.MustCompile(`(?i)^\W*(coming soon|under construction|constructing|work in progress|wip|tbd|tba|todo|untitled( project)?|placeholder|project (title|name)|case study coming soon|in progress|image|project|title|bientôt( disponible)?|en construction|à venir|próximamente|muy pronto|en construcción|em breve|em construção|demnächst|in arbeit|im aufbau|kommt bald|bald verfügbar|prossimamente|in costruzione|in arrivo|binnenkort( beschikbaar)?|in aanbouw)\W*\d{0,3}\W*$`)
	holderRe   = regexp.MustCompile(`(?i)(placehold\.(co|it)|via\.placeholder\.com|placekitten|dummyimage\.com|picsum\.photos|placeholder\.(png|jpe?g|svg|webp))`)
	forRe      = regexp.MustCompile(`(?i)\b(?:for|helps?|helping|where) ((?:[a-z][a-z'’-]*[ ,]+(?:and |& )?){0,4}?(?:people|teams?|businesse?s?|compan(?:y|ies)|founders?|startups?|developers?|designers?|creators?|families|parents|kids|children|women|men|students?|teachers?|freelancers?|agenc(?:y|ies)|brands?|owners?|makers?|engineers?|marketers?|merchants?|sellers?|shops?|stores?|restaurants?|travell?ers?|runners?|writers?|artists?|musicians?|beginners?|professionals?|enterprises?|organi[sz]ations?|readers|africans?|nigerians?|communities|schools|churches|hotels|clinics|doctors|patients|lawyers|investors|traders|gamers|players|drivers|homeowners|landlords|tenants))\b`)
	whatRe     = regexp.MustCompile(`(?i)\b(i am|i['’]m|we are|we['’]re|is (a|an|the)|helps?|makes?|lets?|builds?|building|designs?|sells?|serving|platform|app|apps|software|tools?|agency|studio|shop|store|restaurant|café|cafe|bakery|clinic|salon|hotel|blog|magazine|newsletter|library|framework|api|service|services|game|course|school|church|charity|foundation|marketplace|payments?|bank|analytics|delivery|fashion|furniture|skincare|coffee|wine|photography|infrastructure|workspace|editor|browser|database|assistant|agent|management|automation|solutions?)\b`)
	stockRe    = regexp.MustCompile(`(?i)^\W*(welcome( to .{0,40})?|hello|hi|hey|home|homepage|menu|loading|coming soon)\W*$`)
	tableRe    = regexp.MustCompile(`(?i)\b(book|reserve) (a |your )?(table|appointment|visit|room)\b|^reservations?$|^find a table$`)
	crowdRe    = regexp.MustCompile(`(?i)\b(every|millions?|thousands?|hundreds?|professional|the help of)\b`)
	emptyCart  = regexp.MustCompile(`(?i)^\W*((view|open|your|my|shopping) )*(cart|bag|basket|checkout)\b`)
	menuish    = regexp.MustCompile(`(?i)^\W*(shop|view|see|browse) `)
	sideMenu   = regexp.MustCompile(`(?i)\b(wine|drinks?|cocktails?|allergens?|catering|group|party|sample|events?|christmas|festive)\b`)
	saveRe     = regexp.MustCompile(`(?i)\b(download|print|pdf)\b`)
	writtenRe  = regexp.MustCompile(`(?i)^/20\d\d/|/(blog|posts?|articles?|news|journal|stories|tags?|topics?|category|categories|archives?|authors?)/[^/]`)
	sinceRe    = regexp.MustCompile(`(?i)20\d\d\s*(-|–|—|to|until)\s*(present|now|today|∞|forever|$)`)
	shortRange = regexp.MustCompile(`20\d\d\s*[-–—/]\s*\d\d\b`)
	skipRe     = regexp.MustCompile(`(?i)^\W*(skip to|jump to|accept|we use cookies|search|close|open menu|menu)\b.{0,40}$`)
	vagueRe    = regexp.MustCompile(`(?i)^\W*(learn more|read more|click here|submit|more|see more|discover|explore|find out more)\W*$`)
)

// site is every page that opened, read as a person
type siteView struct {
	host   string
	home   *Looked
	pages  []*Looked
	paths  map[string]bool
	acts   []Act
	text   string // all the words, for "is it anywhere"
	opened int
	en     bool
	tabs   []string
	ld     map[string]bool
	found  map[string]bool   // signals on the pages read now
	before map[string]string // and on pages read another day
	stores bool              // a page of theirs sends people on to an app store: as good as a link to it
	left   map[string]string // text left from a template, by page: looked for once, asked for every kind
}

func (d *diag) view() *siteView {
	v := &siteView{host: d.in.Host, paths: map[string]bool{}, ld: map[string]bool{}, found: map[string]bool{}, before: d.in.Before, left: map[string]string{}}
	var b strings.Builder
	for i := range d.in.Pages {
		l := &d.in.Pages[i]
		if f := l.Browser; f != nil && f.Problem == "" && storeRe.MatchString(f.URL) {
			v.stores = true
		}
		if l.Page == nil || l.Page.Shape == nil || !l.Browser.OK() {
			continue
		}
		if l.Path == "/" {
			v.home = l
		}
		v.pages = append(v.pages, l)
		v.paths[l.Path] = true
		for _, x := range l.Page.Links {
			v.paths[x] = true
		}
		for _, a := range l.Page.Shape.Acts {
			a.On = l.Path
			v.acts = append(v.acts, a)
		}
		for _, id := range signals(l.Page) {
			v.found[id] = true
		}
		v.tabs = append(v.tabs, l.Page.Shape.Tabs...)
		for _, t := range l.Page.JSONLD {
			v.ld[t] = true
		}
		b.WriteString(l.Page.Title + "\n" + l.Page.Description + "\n")
		for _, w := range l.Page.Shape.Words {
			b.WriteString(w.Text + "\n")
		}
	}
	for p := range d.in.Sitemap {
		v.paths[p] = true
	}
	v.opened, v.text = len(v.pages), b.String()
	if v.home != nil {
		lang := v.home.Page.Shape.Lang
		v.en = (lang == "" || strings.HasPrefix(lang, "en")) && english(v.text)
	}
	return v
}

var commonRe = regexp.MustCompile(`(?i)\b(the|and|of|to|you|your|for|with|is|in|we|our)\b`)

// english: a page marked en is often written in something else
func english(s string) bool {
	if len(s) > 20_000 { // a few thousand words are enough to know a language by
		s = strings.ToValidUTF8(s[:20_000], "")
	}
	n := countWords(s)
	return n < 30 || float64(len(commonRe.FindAllString(s, -1)))/float64(n) > 0.06
}

func (v *siteView) act(re *regexp.Regexp) *Act {
	for i := range v.acts {
		if re.MatchString(v.acts[i].Text) {
			return &v.acts[i]
		}
	}
	return nil
}

func (v *siteView) links(re *regexp.Regexp) bool {
	for _, a := range v.acts {
		if re.MatchString(a.Href) {
			return true
		}
	}
	return false
}

func (v *siteView) path(re *regexp.Regexp) bool {
	for p := range v.paths {
		if re.MatchString(p) {
			return true
		}
	}
	return false
}

func (v *siteView) homeText() string {
	var b strings.Builder
	for _, w := range v.home.Page.Shape.Words {
		b.WriteString(w.Text + "\n")
	}
	return b.String()
}

func (v *siteView) says(re *regexp.Regexp) bool { return re.MatchString(v.text) }

func (v *siteView) any(f func(*Shape) bool) bool {
	for _, l := range v.pages {
		if f(l.Page.Shape) {
			return true
		}
	}
	return false
}

func (v *siteView) read() string {
	if v.opened == 1 {
		return "your homepage"
	}
	return fmt.Sprintf("%d pages", v.opened)
}

// opening is the first thing a person reads: the main heading and the words around it, menus aside
func opening(s *Shape) []Words {
	var out []Words
	n, from := 0, 0
	for i, w := range s.Words { // what comes before the main heading is mostly a menu or a banner
		if w.Level == 1 && w.In != "nav" && w.In != "footer" && !stockRe.MatchString(w.Text) {
			from = i
			break
		}
	}
	// a menu written as plain words: a run of five or more links before anything else
	link, plain := map[string]bool{}, from == 0
	for _, a := range s.Acts {
		link[a.Text] = true
	}
	for _, w := range s.Words {
		plain = plain && w.Level != 1
	}
	if from == 0 {
		run := 0
		for run < len(s.Words) && (s.Words[run].In == "nav" || s.Words[run].Level == 0 && countWords(s.Words[run].Text) < 4 && link[s.Words[run].Text]) {
			run++
		}
		if run >= 5 && run < len(s.Words) {
			from = run
		}
	}
	for _, w := range s.Words[from:] {
		if plain && w.Level == 0 && countWords(w.Text) < 4 && link[w.Text] {
			continue
		}
		if w.In == "nav" || w.In == "footer" || countWords(w.Text) == 0 || skipRe.MatchString(w.Text) {
			continue
		}
		// the menu is often written without saying so: single words before the first heading
		if w.In == "header" && w.Level == 0 && countWords(w.Text) < 4 {
			continue
		}
		out = append(out, w)
		if n += countWords(w.Text); n > 70 || len(out) == 7 {
			break
		}
	}
	return out
}

// walled: a host that answers "fine" with a page that only tests whether we are a person
func walled(l *Looked) bool {
	return l != nil && l.Page != nil && l.Page.Words < 120 && wallRe.MatchString(l.Page.Title)
}

/* ── what kind of site ── */

func (v *siteView) kind(platform, host string) (kind string, sure bool, because []string) {
	s := v.home.Page.Shape
	score, why := map[string]int{}, map[string][]string{}
	add := func(k string, n int, reason string, yes bool) {
		if yes {
			score[k] += n
			why[k] = append(why[k], reason)
		}
	}
	var first strings.Builder
	first.WriteString(v.home.Page.Title + ". " + v.home.Page.Description + ". ")
	for _, w := range opening(s) {
		first.WriteString(w.Text + ". ")
	}
	top := first.String()
	ld := func(ts ...string) bool {
		for _, t := range ts {
			if v.ld[t] {
				return true
			}
		}
		return false
	}
	nav := func(re *regexp.Regexp) bool {
		for _, a := range s.Acts {
			if re.MatchString(a.Text) {
				return true
			}
		}
		return false
	}
	work := false
	for _, w := range s.Words {
		work = work || (w.In != "nav" && w.In != "footer" && workRe.MatchString(strings.TrimSpace(w.Text)))
	}
	for _, r := range s.Rows {
		work = work || workRe.MatchString(strings.TrimSpace(r.Title))
	}
	work = work || nav(workRe)
	for _, t := range s.Tabs {
		work = work || workRe.MatchString(t)
	}
	cases, goods := 0, 0
	for p := range v.paths {
		if workPath.MatchString(p) {
			cases++
		}
		if goodsPath.MatchString(p) {
			goods++
		}
	}
	work = work || cases >= 4
	maker := makerRe.FindString(top)
	if strings.HasSuffix(strings.ToLower(maker), "s") { // "for designers" is who reads it, not who made it
		maker = ""
	}
	if maker == "" && designRe.MatchString(top) {
		maker = "what you do"
	}
	i, we := firstRe.MatchString(top), weRe.MatchString(top)
	// "Design Studio @ Shopify" is where a person works, not what the site is
	if (i || (maker != "" && named(v.home.Page, host))) && !weOur.MatchString(top) {
		we = false
	}
	self := v.home.Page.Title + ". " + v.home.Page.Description
	blog := blogWord.MatchString(self) || strings.HasSuffix(host, ".blog") || aBlog.MatchString(top)
	press := pressRe.MatchString(self) && !appRe.MatchString(top) && !toolRe.MatchString(self)
	whose := i && (named(v.home.Page, host) || ownName(v.home.Page.Title, opening(s)))
	dated, more, shops, devices := len(s.Dates), 0, 0, 0
	for _, w := range s.Words {
		if dayRe.MatchString(w.Text) && len(s.Dates) < 4 {
			dated++
		}
	}
	for _, a := range s.Acts {
		for re, n := range map[*regexp.Regexp]*int{readOn: &more, shopFor: &shops, onDevice: &devices} {
			if re.MatchString(a.Text) {
				*n++
			}
		}
	}
	price := nav(priceNav)
	signup, login := nav(signupRe) || nav(signupAbroad), nav(loginRe) || nav(loginAbroad)
	price = price || nav(priceAbroad)
	badges := v.stores || v.links(storeRe)
	// "checkout" and "buy now" are also what a bank or a payments company writes about
	cart := nav(cartSure) || nav(cartAbroad)
	gives := nav(giveRe) || nav(giveAbroad)

	// what the menu is made of says as much as any one sign in it
	menu := func(re *regexp.Regexp) int {
		seen := map[string]bool{}
		for _, a := range s.Acts {
			if t := strings.ToLower(strings.TrimSpace(a.Text)); re.MatchString(t) {
				seen[t] = true
			}
		}
		return len(seen)
	}
	// what it calls itself, in its title or description, is the best sign there is
	for k, re := range calls {
		if m := re.FindString(self); m != "" {
			add(k, 4, "It calls itself “"+strings.ToLower(joinEnd.ReplaceAllString(strings.TrimSpace(m), ""))+"”", true)
		}
	}
	add("portfolio", 3, "Its first words say who the person is and what they do", iAm.MatchString(top))
	add("app", 3, "People sign up and use it on a phone", badges && (signup || login || signupAbroad.MatchString(top)) && !price && !softRe.MatchString(top))
	add("software", 3, "It keeps or moves people's money", moneyWork.MatchString(self) && (signup || login || signupAbroad.MatchString(top)))
	add("blog", -4, "", gives && menu(causes) >= 2)
	add("blog", -4, "", calls["event"].MatchString(self) || calls["software"].MatchString(self) && !press)
	add("event", 3, "Its title or description has a date", eventDate.MatchString(self) && (eventWord.MatchString(self) || menu(stage) > 0))
	add("event", 3, "Its menu has speakers, tickets or a line up", menu(stage) >= 1 && !price)
	add("store", -5, "", (press || calls["blog"].MatchString(self)) && !ld("Product"))
	add("software", -4, "", (press || calls["blog"].MatchString(self)) && !price && !ld("SoftwareApplication", "WebApplication"))

	add("store", 3, "Its menu is a shop's", menu(shelves) >= 2)
	add("software", 3, "Its menu is a software product's", menu(manuals) >= 2)
	add("nonprofit", 3, "Its menu is about its impact and how to help", menu(causes) >= 2)
	add("blog", 3, "Its menu is a newspaper's", menu(desks) >= 3)
	add("local", 3, "Its menu has food or private dining on it", menu(tables) >= 1)
	add("studio", 2, "Its menu has services and work", !i && !price && !login && work && menu(services) >= 1)

	add("portfolio", 3, "It says “"+strings.ToLower(maker)+"”", maker != "" && maker != "what you do")
	add("portfolio", 3, "It describes design or development work", maker == "what you do")
	add("portfolio", 3, "It speaks as one person", i)
	add("portfolio", 3, "It has a section for work", work)
	add("portfolio", 2, "It is marked up as a person", ld("Person", "ProfilePage"))
	add("portfolio", 2, "It carries a person's name", (i || maker != "" || work) && named(v.home.Page, host))
	add("portfolio", 2, "It is about one person", whose)
	add("portfolio", 3, "It says it is a personal site", ownSite.MatchString(top))
	add("portfolio", -4, "", we || (price || login) && !whose)
	add("local", -4, "", eventWord.MatchString(v.home.Page.Title)) // where an event is held
	add("software", -3, "", whose)
	add("portfolio", -3, "", blog)
	add("studio", 4, "It speaks as a team that takes on work", we)
	add("studio", 3, "It has a section for work", work && we)
	add("studio", 2, "It names its clients", we && nav(regexp.MustCompile(`(?i)^(our |select(ed)? )?clients$`)))
	add("studio", 2, "It invites people to start a project", we && nav(regexp.MustCompile(`(?i)^start (a|your) project$`)))
	add("studio", -3, "", login || price)
	add("software", 3, "It is marked up as software", ld("SoftwareApplication", "WebApplication"))
	add("software", 3, "It has a page for prices", price)
	add("software", 3, "It asks people to sign up", signup)
	add("software", 2, "It has a sign in", login || s.Password)
	add("software", 3, "It describes software", softRe.MatchString(top))
	posts := 0
	for p := range v.paths {
		if postPath.MatchString(p) {
			posts++
		}
	}
	mostly := posts >= 20 && posts*10 > len(v.paths)*7
	getApp := nav(getAppRe)
	add("store", 2, "It has a shop", nav(regexp.MustCompile(`(?i)^(shop|store)$`)))
	add("app", 4, "It links to an app store", badges)
	add("app", 3, "It describes an app", appRe.MatchString(top))
	add("app", 3, "It asks people to get the app", getApp)
	add("app", 2, "It calls itself an app", badges && !appRe.MatchString(top) && anApp.MatchString(self))
	add("app", -4, "", dated >= 4 && posts >= 5)                    // a blog that writes about apps
	add("app", 3, "", getApp && !price && !softRe.MatchString(top)) // it signs people up, but the app is the thing
	add("app", 2, "It is made for phones or Macs", devices >= 2)
	add("app", -3, "", price && login || mostly)
	add("store", 5, "It runs on Shopify", platform == "shopify")
	add("store", 4, "It has a cart", cart)
	add("store", 2, "It says what to buy", !cart && nav(cartRe) && !login && !signup)
	add("store", 3, "It is marked up with products", ld("Product", "OnlineStore") && !ld("SoftwareApplication", "WebApplication"))
	add("store", 2, "It shows prices", len(moneyRe.FindAllString(v.text, 6)) >= 5)
	add("store", 3, "It asks people to shop", shops >= 2)
	add("store", 2, "It has pages for its products", goods >= 5 && !login && !signup)
	add("store", -3, "", price && (login || signup || !nav(cartRe)))
	add("store", -3, "", gives)
	// builders add an empty LocalBusiness to every site, so it only counts with an address in it
	h := v.home.Page
	add("local", 4, "It is marked up as a local business", h.Local && !contains(h.LocalMissing, "address") && !contains(h.LocalMissing, "structured data"))
	add("local", 2, "It says what sort of place it is", ld("Restaurant", "CafeOrCoffeeShop", "Bakery", "BarOrPub", "FoodEstablishment", "HairSalon", "BeautySalon", "DaySpa", "Dentist", "Hotel", "MedicalClinic", "ExerciseGym"))
	add("local", 2, "It gives a street address", streetRe.MatchString(v.homeText()) && !price && !login && !signup)
	add("local", 3, "It says “"+strings.ToLower(placeAbroad.FindString(top))+"”", !foodRe.MatchString(top) && placeAbroad.MatchString(top))
	add("local", 4, "It takes bookings", nav(tableRe) || nav(tableAbroad) && !price && !login || foodRe.MatchString(top) && nav(regexp.MustCompile(`(?i)^book (now|online|your stay|a stay)\W*$`)))
	add("store", -3, "", nav(tableRe)) // a restaurant that also sells its mugs is a restaurant
	add("local", -4, "", we || (price && (signup || login)))
	add("local", 2, "It has a phone number to call", s.Phone != "")
	add("local", 2, "It links to a map", v.links(mapsRe))
	// many sites say "find us" or "open today" somewhere, so on its own it says little
	visit := placeRe.MatchString(v.text) || hoursRe.MatchString(v.text)
	seat := s.Phone != "" || v.links(mapsRe) || foodRe.MatchString(top) || placeAbroad.MatchString(top) || nav(tableRe) || streetRe.MatchString(v.homeText()) && !signup || menu(tables) > 0
	add("local", 3, "It talks about opening hours or visiting", visit && seat)
	add("local", 1, "", visit && !seat)
	add("local", 3, "It says “"+strings.ToLower(foodRe.FindString(top))+"”", foodRe.MatchString(top))
	add("local", -4, "", nav(giveRe) && !foodRe.MatchString(top))
	add("portfolio", -3, "", mostly || dated >= 4 && (!work || posts >= 5 && posts*2 > len(v.paths)))
	add("blog", 1, "", mostly)
	add("blog", 2, "It has a feed or a newsletter to follow", dated >= 4 && nav(feedNav))
	add("blog", 3, "It is marked up as a blog", ld("Blog", "NewsMediaOrganization"))
	add("blog", 3, "Its homepage is a list of dated posts", dated >= 4)
	add("blog", 4, "It calls itself a blog", blog)
	add("blog", 3, "It says it is for reading", !blog && blogSays.MatchString(self))
	add("blog", 2, "Its homepage is a list of things to read", more >= 3)
	add("blog", 2, "Most of its pages are posts", posts >= 5 && posts*2 > len(v.paths))
	add("blog", 3, "", posts >= 20 && posts*10 > len(v.paths)*6 && !price && !login && !cart && !badges && !causeRe.MatchString(top))
	add("blog", 4, "It calls itself a magazine, a podcast or the news", !blog && press)
	add("blog", 3, "It has episodes to follow", nav(episodes) && !press)
	add("blog", 2, "Its homepage is marked up as news", ld("NewsArticle") && !price && !cart)
	add("software", -3, "", ld("NewsArticle") && !price && !ld("SoftwareApplication", "WebApplication"))
	add("blog", 2, "It talks about posts", postRe.MatchString(v.text) && nav(blogNav))
	add("blog", -3, "", !blog && (price || cart || (signup && softRe.MatchString(top) && !ld("NewsArticle"))))
	add("software", -4, "", blog && !ld("SoftwareApplication", "WebApplication"))
	add("nonprofit", 4, "It asks for donations", gives)
	add("nonprofit", 3, "It describes a cause", !causeRe.MatchString(top) && (causeAbroad.MatchString(top) || gives && causeAbroad.MatchString(v.homeText())))
	add("app", 3, "It says which iPhone or Android it needs", regexp.MustCompile(`(?i)\b(ios|ipados|macos|android) \d+(\.\d+)? or (later|newer|above)|\bfor iphone(,| and|\.)`).MatchString(v.homeText()))
	add("nonprofit", -3, "", mostly && !causeRe.MatchString(top))
	add("nonprofit", 1, "", causeRe.MatchString(v.text))
	add("nonprofit", 3, "It describes a cause", causeRe.MatchString(top) || causeRe.MatchString(v.homeText()) && (strings.HasSuffix(host, ".org") || strings.Contains(host, ".org.")) || nav(giveRe) && regexp.MustCompile(`(?i)\bdonat`).MatchString(top))
	add("nonprofit", 3, "It is marked up as a charity", ld("NGO"))

	v.newer(host, top, score, add, ld, nav, map[string]bool{"work": work, "maker": maker != "", "i": i, "we": we, "blog": blog || dated >= 4 || posts >= 3, "sells": price || login || cart})

	best, second := "", 0
	for _, k := range kindOrder {
		switch n := score[k]; {
		case best == "" || n > score[best]:
			if best != "" {
				second = max(second, score[best])
			}
			best = k
		default:
			second = max(second, n)
		}
	}
	if score[best] < 5 {
		return "", false, nil
	}
	for _, w := range why[best] {
		if w != "" {
			because = append(because, w)
		}
	}
	// two signs of different sorts, and clearly ahead of anything else it could be
	sure = score[best] >= 6 && len(because) >= 2 && score[best] >= second+3
	// "a platform for…" with a sign in is also how communities and publications talk
	if best == "software" && !price && !ld("SoftwareApplication", "WebApplication") && menu(manuals) < 2 && dated >= 4 {
		sure = false
	}
	// many companies have a busy news page. A blog says so, or is laid out as one
	if best == "blog" && !blog && !press && more < 3 && !nav(feedNav) && menu(desks) < 3 && !nav(episodes) && !ld("Blog", "NewsMediaOrganization") && !blogSays.MatchString(self) {
		sure = false
	}
	return best, sure, because
}

// named: the site is called by a person's name, and lives at it
// ownName: the title starts with a person's name, and the opening says it too
func ownName(title string, open []Words) bool {
	t := strings.TrimSpace(titleEnd.Split(title, 2)[0])
	if !nameRe.MatchString(t) {
		return false
	}
	for _, w := range open {
		if strings.Contains(w.Text, t) {
			return true
		}
	}
	return false
}

func named(p *Page, host string) bool {
	host = strings.Map(func(r rune) rune {
		if r == '.' || r == '-' {
			return -1
		}
		return r
	}, strings.TrimPrefix(strings.ToLower(host), "www."))
	for _, t := range regexp.MustCompile(`\s*[|•·–—:,-]\s+`).Split(p.Title, -1) {
		if t = strings.TrimSpace(t); nameRe.MatchString(t) && strings.HasPrefix(host, strings.ToLower(strings.Fields(t)[0])) {
			return true
		}
	}
	return false
}

/* ── the first words ── */

// what is being told to visitors, and not what the site is: an offer, the news, a button, a notice
var tellsRe = regexp.MustCompile(`(?i)(\d+ ?% off|\b(save up to|limited time|stay (up to date|ahead|tuned|in the loop)|(our|weekly|the) newsletters?|rewards?|ranked #|[\d.]+[mk]?\+? downloads|this (website|site|page) (is|uses|was)|your (gift|browser|cart|order|support)|returns? (this|on)|is the new|talk (with|to) (our|us|an?)|now (available|open|live|hiring)|introducing|announcing|meet the|breaking|best-?sellers|sold out|learn more|read more|read the|unable to|we are closed|closed (for|today|on)|reservations?|email updates|for emails|working on it|gift helps|payment options|track an order|says|help page|watch the|black friday|cyber monday|christmas|festive|holiday (gift|season)|give someone|cookies|skip to|sign in|log ?in|terms|privacy policy|copyright|all rights)\b|^(book|join|buy|shop now|subscribe|register|download|discover|connect|see|explore|get (started|the|our|\d)) )`)

// thingRe is a thing a business can be, and what it is for
var thingRe = regexp.MustCompile(`(?i)\b(platform|apps?|software|tools?|toolkit|toolchain|agency|studio|consultancy|shop|store|blog|magazine|publication|library|framework|api|game|marketplace|infrastructure|workspace|editor|browser|database|assistant|crm|analytics|payments?|alternative|foundation|charity|conference|festival|newsletter|journal|course|school|church|builder|tracker|manager|recorder|generator|monitoring|hosting|email|automation)s?\b`)

// describes says whether a line tells what this is. Near the top a thing is enough ("Email for developers");
// further down it has to be about the site itself, or it may be a story, an offer or a customer
func describes(t string, top bool, host string) bool {
	n := len(strings.Fields(t))
	if n < 2 || n > 45 || moneyRe.MatchString(t) || tellsRe.MatchString(t) || strings.HasSuffix(t, "?") {
		return false
	}
	if itselfRe.MatchString(t) && whatRe.MatchString(t) || len(siteName(host)) > 2 && strings.Contains(squeezed(strings.Join(strings.Fields(t)[:min(n, 4)], " ")), siteName(host)) && (whatRe.MatchString(t) || foodRe.MatchString(t)) && n > 3 {
		return true
	}
	if makerRe.MatchString(t) || designRe.MatchString(t) || foodRe.MatchString(t) {
		return top || n <= 25
	}
	return thingRe.MatchString(t) && (top || forRe.MatchString(t)) && n >= 3
}

func (v *siteView) first(kind string) (open string, out []FirstWord) {
	s := v.home.Page.Shape
	ws := opening(s)
	if len(ws) == 0 {
		return "", nil
	}
	lead := ws[0]
	for _, w := range ws {
		if w.Level == 1 {
			lead = w
			break
		}
	}
	open = clip(lead.Text, 120)
	if !v.en {
		return open, nil // our word lists are English
	}
	what, who := FirstWord{ID: "what", Answer: "unsure"}, FirstWord{ID: "who", Answer: "unsure"}
	words := 0
	for n, w := range append([]Words{lead}, ws...) {
		if stockRe.MatchString(w.Text) || menuish.MatchString(w.Text) {
			continue
		}
		words += countWords(w.Text)
		if what.Answer != "yes" && n < 5 && describes(w.Text, n <= 2 || w.Level > 0, v.host) {
			what.Answer, what.Quote = "yes", around(w.Text, nil)
		}
		if m := forRe.FindStringIndex(w.Text); who.Answer != "yes" && n < 5 && m != nil && !crowdRe.MatchString(w.Text[m[0]:m[1]]) {
			who.Answer, who.Quote = "yes", around(w.Text, m)
		}
	}
	// nearly nothing there at all: the name of the site, and that is it
	t := v.home.Page.Title
	told := countWords(t) >= 3 && (whatRe.MatchString(t) || makerRe.MatchString(t) || designRe.MatchString(t) || foodRe.MatchString(t))
	if what.Answer != "yes" && words <= 12 && !told {
		what.Answer, what.Quote = "no", open
	}
	// the page doesn't say it outright, but its title does: that is only seen on Google and on the tab
	if what.Answer == "unsure" && countWords(t) >= 3 && !stockRe.MatchString(t) {
		what.Answer, what.Quote = "title", clip(t, 105)
	}
	next, asks := FirstWord{ID: "next", Answer: "no"}, ""
	step := regexp.MustCompile(signupRe.String() + `|` + cartRe.String() + `|` + contactRe.String() + `|` + giveRe.String() + `|` + placeRe.String() + `|(?i)^\W*(download|install|call|order|book|view (my |our )?work|see (my |our )?work|get (the|it|your)|buy|apply|join|subscribe|try)\b`)
	// where the job is a sign-up or a sale, "Contact" in the menu isn't the step: only said when there is no other
	sells := kind == "software" || kind == "app" || kind == "store"
	for _, a := range s.Acts {
		if a.In == "footer" || a.Text == "" || countWords(a.Text) > 12 || emptyCart.MatchString(a.Text) {
			continue
		}
		if sells && contactRe.MatchString(a.Text) && !signupRe.MatchString(a.Text) {
			if next.Answer != "yes" && asks == "" {
				asks = clip(a.Text, 60)
			}
			continue
		}
		if step.MatchString(a.Text) || strings.HasPrefix(strings.ToLower(a.Href), "mailto:") {
			next.Answer, next.Quote = "yes", clip(a.Text, 60)
			if strings.Contains(a.Text, "[email") { // Cloudflare's cover for an address: people see the real one
				next.Quote = ""
			}
			break
		}
		if next.Quote == "" && a.In != "nav" && vagueRe.MatchString(a.Text) {
			next.Answer, next.Quote = "unsure", clip(a.Text, 60)
		}
	}
	if next.Answer != "yes" && asks != "" {
		next.Answer, next.Quote = "yes", asks
	}
	if next.Answer == "no" && (s.Email != "" || s.Form || s.Signup) {
		next.Answer = "unsure"
	}
	return open, []FirstWord{what, who, next}
}

// around is a sentence of the page's own words, cut around the part that matters
func around(s string, at []int) string {
	if len([]rune(s)) <= 110 {
		return s
	}
	if at == nil || at[1] <= 100 {
		return clip(s, 105)
	}
	from := strings.LastIndexAny(s[:at[0]], ".!?") + 1
	if at[1]-from > 110 {
		from = max(0, at[0]-60)
		if i := strings.IndexByte(s[from:], ' '); i >= 0 {
			from += i + 1
		}
		return "…" + clip(strings.TrimSpace(strings.ToValidUTF8(s[from:], "")), 105)
	}
	return clip(strings.TrimSpace(s[from:]), 110)
}

/* ── what stands in the way ── */

// checkFor is which kinds of site a check is about; the rest are about every site
var checkFor = map[string][]string{"W1": {"portfolio", "studio"}, "W2": {"portfolio", "studio", "software", "store", "local", "nonprofit"}, "W3": {"portfolio", "studio", "software"}, "W4": {"software"}, "W5": {"software", "studio"}, "W6": {"store"}, "W7": {"local"}, "W8": {"local"}, "W9": {"blog"}, "W10": {"blog"}, "W11": {"nonprofit"}, "W12": {"app"},
	"W19": {"portfolio", "studio", "local", "nonprofit"}, "W26": {"local"}, "W27": {"local", "store"}, "W29": {"portfolio", "studio"}, "W30": {"studio", "store", "nonprofit", "software"}, "W31": {"store", "software", "app", "nonprofit"},
	"W34": {"portfolio"}, "W35": {"software", "app", "studio", "nonprofit"}, "W36": {"software", "app", "studio", "nonprofit"}, "W37": {"software", "studio"}, "W44": {"local", "store", "event", "blog"}, "W52": {"software", "studio", "store", "local", "nonprofit", "app", "event"}, "W53": {"portfolio", "personal"}, "W55": {"event"}, "W56": {"prelaunch"}}

// unmeasured: what a check needs wasn't there to look at, so it neither passed nor failed
func (d *diag) unmeasured(id string) bool {
	in := d.in
	switch id {
	case "W21", "W22", "W54":
		return !in.Looked
	case "W25":
		return in.Web == nil || in.Web.Moved == ""
	case "W51":
		return in.Ends.IsZero()
	case "W52":
		return in.Mail == nil || !in.Mail.Takes
	case "W53":
		return in.Web == nil || in.Web.GitHub == ""
	case "W50":
		h := d.look["/"]
		return h == nil || h.Browser == nil || h.Browser.CertTo.IsZero()
	}
	return false
}

func (d *diag) goal() {
	v := d.view()
	if v.home == nil || walled(v.home) || wall(v.home) != "" {
		return
	}
	if quiet(v.home.Page) { // the technical checks, and no opinion
		d.r.Quiet = true
		return
	}
	// a page we couldn't read is never judged: its words come first, and that is another problem
	if v.home.Page.Words < 20 || (v.home.Page.Container != "" && v.home.Page.Words < 100) {
		return
	}
	for _, i := range d.issues {
		if i.ID == "A6" && contains(i.Pages, "/") {
			return
		}
	}
	g := &Purpose{Read: v.opened, Asks: map[string][]Asked{}, Found: []Issue{}, Flaws: map[string][]int{}, Tabs: v.home.Page.Shape.Tabs, Because: []string{}}
	g.Kind, g.Sure, g.Because = v.kind(d.r.Platform, d.in.Host)
	if g.Because == nil {
		g.Because = []string{}
	}
	g.Opening, g.First = v.first(g.Kind)
	if g.First == nil {
		g.First = []FirstWord{}
	}
	g.second(d.in.Reading)
	if len(g.First) > 0 && g.First[0].Answer != "yes" && v.en {
		if own := v.ownLines(g.Opening); len(own) > 0 {
			g.First[0].Own = &own[0]
		}
	}
	if contains(kindOrder, d.in.Kind) {
		g.Kind, g.Sure, g.Chosen, g.Because, g.Wants = d.in.Kind, true, true, []string{"You told us"}, d.in.Wants
	}
	for _, k := range kindOrder {
		c := en.Kinds[k]
		g.Kinds = append(g.Kinds, GoalKind{k, c.Name, c.Job, c.Ask, map[bool][]string{true: wordsOf(k)}[d.in.Outside]})
		if d.in.Outside || (g.Sure && k == g.Kind) {
			is := d.flaws(v, g, k)
			g.keep(k, is)
			g.Asks[k] = v.asks(k, g, is)
		}
	}
	g.wonder(d.in.Reading)
	g.keep("", d.flaws(v, g, ""))
	d.r.Goal = g
}

// judged is the kind the findings are about
func (g *Purpose) judged() string {
	if g == nil || !g.Sure {
		return ""
	}
	return g.Kind
}

// mine puts the goal findings among the owner's other ones, so they can be fixed, hidden and proven
func (d *diag) mine() {
	g := d.r.Goal
	if g == nil {
		return
	}
	bad, maybe := map[string]bool{}, map[string]bool{}
	for _, i := range g.flaws() {
		if bad[i.ID] || maybe[i.ID] {
			continue
		}
		unseen := i.Confidence == "low" && i.ID != "W15" // an old year in the footer was seen
		bad[i.ID], maybe[i.ID] = !unseen, unseen
		i.tier, i.counts = "W", len(i.Pages) == 0 || d.share(i.Pages) >= R.Minimums.PageShare
		if i.Affected, i.AffectedText, i.Source = d.reach(i.Pages, false); i.AffectedText == "" {
			i.Source = SrcCheck
		}
		d.issues = append(d.issues, &i)
	}
	kind := ""
	if g.Sure {
		kind = g.Kind
	}
	for _, c := range R.Checks {
		if c.Tier != "W" {
			continue
		}
		switch ks, some := checkFor[c.ID]; {
		case bad[c.ID]:
			d.check(c.ID, "fail", "", SrcCheck)
		case maybe[c.ID]: // only a maybe on its card, so not a red cross here
			d.check(c.ID, "unknown", "We didn't see it", SrcCheck)
		case some && !contains(ks, kind): // a studio has no deliveries: not a thing it got right
		case c.ID == "W16" && (len(g.First) == 0 || g.First[0].Answer == "unsure"):
			d.check(c.ID, "unknown", "", SrcCheck)
		case d.unmeasured(c.ID):
			d.check(c.ID, "unknown", "Not measured", SrcCheck)
		default:
			d.check(c.ID, "pass", "", SrcCheck)
		}
	}
	g.Found, g.Flaws = []Issue{}, map[string][]int{} // they live among the issues now
}

func (d *diag) flaws(v *siteView, g *Purpose, kind string) []Issue {
	var out []*Issue
	home := v.home.Page.Shape
	c := en.Kinds[kind]
	say := func(id, variant, conf string, pages []string, x vars, quotes []string, ev ...Fact) {
		if x == nil {
			x = vars{}
		}
		agree(x, len(pages))
		key := id
		if variant != "" {
			key += "_" + variant
		}
		t := en.Issues[key]
		u := d.in.Origin + "/"
		if len(pages) > 0 {
			u = d.in.Origin + pages[0]
			x["pages"] = pagesText(pages)
		}
		x["url"], x["origin"], x["id"], x["read"] = u, d.in.Origin, id, v.read()
		if x["reader"] == "" {
			x["reader"] = "Someone new"
			if c.Reader != "" {
				x["reader"] = c.Reader
			}
		}
		i := &Issue{ID: id, Variant: variant, Stage: R.Check(id).Stage, Title: fill(t.Title, x), Text: fill(t.Text, x), Why: fill(t.Why, x), Pages: pages, Source: SrcCheck, Confidence: conf, ConfidenceWhy: "We read " + v.read() + " the way a visitor would.",
			Effort: R.Check(id).Effort, Wait: fill(t.Wait, x), Evidence: ev, Quotes: quotes, v: x}
		if id == "W16" && len(quotes) > 0 {
			i.Own = v.ownLines(quotes[0])
		}
		for _, s := range t.Steps["default"] {
			i.Steps = append(i.Steps, fill(s, x))
		}
		i.FixedWhen = fill(t.Expect, x)
		goal := R.weigh(kind, id)
		i.sev, i.area, i.fatal = R.severityOf(key), R.Check(id).Area, goal == 3
		i.rank = goal * float64(i.sev) * R.Sure[conf] * reachOf(pages, d.in.Pages) / R.Days[i.Effort]
		if i.weight = min(1, goal*float64(i.sev)/6); d.in.Outside {
			d.prompts(i)
		}
		out = append(out, i)
	}
	reach := v.has("contact") || v.path(regexp.MustCompile(`(?i)/(contact|contact-us|get-in-touch|hire)(/|$)`))
	// behind a closed tab, or drawn by code after the page opens, there may be more: say "maybe"
	found := "medium"
	if len(home.Tabs) > 0 || (v.opened == 1 && len(v.home.Page.Links) > 3) {
		found = "low"
	}

	/* the work (portfolio, studio) */
	if kind == "portfolio" || kind == "studio" {
		d.work(v, kind, say)
	}
	if kind != "" && kind != "blog" && kind != "app" && !reach {
		if !v.has("social") {
			say("W2", "", found, nil, nil, nil)
		}
	}
	if v.en {
		step := map[string]struct {
			re           *regexp.Regexp
			act, example string
		}{
			"portfolio": {contactRe, "hire you or get in touch", "Available for work. Email me"},
			"studio":    {contactRe, "start a project with you", "Start a project"},
			"software":  {regexp.MustCompile(signupRe.String() + `|(?i)\b(download|install|contact sales|buy|get )\b`), "sign up or try it", "Start free"},
		}[kind]
		if step.re != nil && reach && len(home.Acts) > 2 && home.Email == "" && !home.Form && !home.Signup {
			yes := false
			for _, a := range home.Acts {
				yes = yes || step.re.MatchString(a.Text)
			}
			if !yes {
				say("W3", "", map[bool]string{true: "low", false: "medium"}[found == "low" || len(home.Social) > 0], []string{"/"}, vars{"act": step.act, "example": step.example}, nil)
			}
		}
		switch kind {
		case "software":
			if !v.has("price") && !v.path(pricePath) {
				say("W4", "", found, nil, nil, nil)
			}
		case "store":
			if !v.has("returns") && !v.path(returnsRe) {
				say("W6", "", found, nil, nil, nil)
			}
		case "local":
			var miss []string
			if !v.has("address") {
				miss = append(miss, "address")
			}
			if !v.has("hours") {
				miss = append(miss, "opening hours")
			}
			if !v.has("phone") {
				miss = append(miss, "phone number to tap")
			}
			if len(miss) > 0 {
				sure := found
				if len(miss) == 1 { // one of the three is a gap, not a wall
					sure = "low"
				}
				say("W7", "", sure, nil, vars{"what": strings.Replace(list(miss), " and ", " or ", 1)}, nil)
			}
		case "blog":
			if !v.has("follow") {
				say("W10", "", found, nil, nil, nil)
			}
		case "nonprofit":
			if !v.has("give") {
				say("W11", "", found, nil, nil, nil)
			}
		}
		if (kind == "software" || kind == "studio") && !v.has("vouch") {
			say("W5", "", "low", nil, nil, nil)
		}
		if len(g.First) > 0 && g.First[0].Answer == "no" && kind != "store" { // a shop's shelves say it
			say("W16", "", map[bool]string{true: "medium", false: "low"}[g.Sure && len(home.Words) < 60], []string{"/"}, vars{"quote": "“" + g.Opening + "”"}, []string{g.Opening}, Fact{"The first words on the page: “" + g.Opening + "”", SrcCheck})
		}
	}
	if kind == "app" && !v.has("app") {
		say("W12", "", found, nil, nil, nil)
	}
	if kind == "blog" {
		newest := ""
		for _, l := range v.pages {
			// the list of posts shows its own dates; the date on a post can be a comment's
			if l.Path != "/" && len(home.Dates) > 0 {
				continue
			}
			for _, x := range l.Page.Shape.Dates {
				if x > newest && x <= d.in.Now.Format("2006-01-02") {
					newest = x
				}
			}
		}
		if at, err := time.Parse("2006-01-02", newest); err == nil && d.in.Now.Sub(at) > 365*24*time.Hour {
			say("W9", "", "medium", nil, vars{"when": at.Format("January 2006")}, nil, Fact{"Newest date on the page: " + at.Format("2 January 2006"), SrcCheck})
		}
	}
	if kind == "local" {
		for _, a := range v.acts {
			if u, err := url.Parse(a.Href); err == nil && menuRe.MatchString(a.Text) && !sideMenu.MatchString(a.Text) && strings.HasSuffix(strings.ToLower(u.Path), ".pdf") {
				// beside a menu written on the page, the file is there for those who want it
				if l := d.look[a.On]; saveRe.MatchString(a.Text) && l != nil && l.Page != nil && l.Page.Words >= 80 {
					continue
				}
				say("W8", "", "high", []string{a.On}, vars{"quote": "“" + a.Text + "”"}, []string{a.Text}, Fact{"“" + a.Text + "” opens " + clip(a.Href, 120), SrcCheck})
				break
			}
		}
	}
	d.unfinished(v, say)
	d.more(v, g, kind, found, reach, say)

	sort.SliceStable(out, func(a, b int) bool {
		if x, y := out[a].Confidence == "low", out[b].Confidence == "low"; x != y {
			return y
		}
		return before(out[a], out[b])
	})
	is := []Issue{}
	for _, f := range out {
		is = append(is, *f)
	}
	return is
}

// filler is words that came with a template and were never replaced
func filler(s *Shape) string {
	for _, w := range s.Words {
		// an article about lorem ipsum isn't unfinished
		if m := fillerRe.FindString(w.Text); m != "" && w.In != "nav" && (countWords(w.Text) <= 40 || strings.Contains(strings.ToLower(w.Text), "lorem ipsum dolor")) {
			return m
		}
	}
	return ""
}

type sayer func(id, variant, conf string, pages []string, x vars, quotes []string, ev ...Fact)

// a link that opens something on the page, by its class
var openerRe = regexp.MustCompile(`(?i)(^|[\s_-])(js|drawer|menu|toggle|trigger|dropdown|accordion|tab|modal|popup|open)([\s_-]|$)`)

var logoRe = regexp.MustCompile(`(?i)\b(logo|icon|avatar|flag|badge)\b`)

// work: is there any, is it finished, and does anything say what it is
func (d *diag) work(v *siteView, kind string, say sayer) {
	type place struct {
		path  string
		row   Row
		named bool // the page itself calls it work
	}
	var best *place
	for _, l := range v.pages {
		for _, r := range l.Page.Shape.Rows {
			logos := 0
			for _, p := range r.Pieces {
				if logoRe.MatchString(p.Name) || logoRe.MatchString(p.Src) {
					logos++
				}
			}
			if logos*2 > len(r.Pieces) {
				continue
			}
			x := place{l.Path, r, workRe.MatchString(strings.TrimSpace(r.Title))}
			if best == nil || (x.named && !best.named) || (x.named == best.named && l.Path == best.path && len(r.Pieces) > len(best.row.Pieces)) {
				best = &x
			}
		}
	}
	if best == nil {
		// work shown as plain links, or on its own pages, is still work
		if v.act(workRe) != nil || v.path(regexp.MustCompile(`(?i)/(works?|projects?|portfolio|case-stud(y|ies))(/|$)`)) || v.any(func(s *Shape) bool { return len(s.Tabs) > 0 }) {
			return
		}
		for _, l := range v.pages {
			for _, w := range l.Page.Shape.Words {
				if w.Level > 0 && workRe.MatchString(strings.TrimSpace(w.Text)) {
					return
				}
			}
		}
		if kind == "portfolio" && v.en {
			say("W1", "none", "low", nil, nil, nil)
		}
		return
	}
	var empty, bare []string
	loading := ""
	for _, p := range best.row.Pieces {
		real := p.Media && p.Src != "" && !holderRe.MatchString(p.Src)
		switch {
		case !real && !p.Media && waitingRe.MatchString(p.Shown) || holderRe.MatchString(p.Src):
			empty = append(empty, either(p.Shown, p.Name, "an empty picture"))
		case countWords(p.Shown) < 2 || waitingRe.MatchString(p.Shown):
			bare = append(bare, p.Name)
			if loading == "" {
				loading = p.Busy
			}
		}
	}
	n := len(best.row.Pieces)
	under := ""
	if t := strings.TrimSpace(best.row.Title); t != "" && countWords(t) <= 5 {
		under = " under “" + t + "”"
	}
	conf := map[bool]string{true: "high", false: "medium"}[best.named]
	switch {
	case len(empty) >= 2 && len(empty)*2 >= n:
		q := quotes(empty, 3)
		say("W1", "waiting", conf, []string{best.path}, vars{"n": fmt.Sprint(len(empty)), "all": fmt.Sprint(n), "under_start": map[bool]string{true: "U" + strings.TrimPrefix(under, " u") + " we read ", false: "We read "}[under != ""], "quotes": q}, empty[:min(len(empty), 6)], Fact{"Pieces with nothing in them: " + q, SrcCheck})
	case len(bare) >= 3 && len(bare)*4 >= n*3 && best.named:
		var tabs, names []string
		for _, l := range v.pages {
			if l.Path == best.path {
				tabs = l.Page.Shape.Tabs
			}
		}
		more := ""
		if len(tabs) > 0 {
			more = " The “" + list(tabs) + "” tab may say more, but it is closed when the page opens."
		}
		for _, b := range bare {
			if b != "" && !regexp.MustCompile(`(?i)\.(png|jpe?g|webp|mp4|gif)$`).MatchString(b) {
				names = append(names, b)
			}
		}
		ev := []Fact{}
		if len(names) > 0 {
			ev = append(ev, Fact{"Named only for screen readers: " + quotes(names, 3), SrcCheck})
		}
		if loading != "" {
			ev = append(ev, Fact{"The only words sent with the first one are its loading label: “" + loading + "”", SrcCheck})
		}
		say("W1", "", "high", []string{best.path}, vars{"n": fmt.Sprint(len(bare)), "under": under, "tabs": more}, names[:min(len(names), 6)], ev...)
	}
}

// unfinished: what was left behind. Said as what a visitor sees, never as a judgement of the owner
func (d *diag) unfinished(v *siteView, say sayer) {
	var pages, words []string
	spots := 0
	seen := map[string]bool{}
	for _, l := range v.pages {
		m, looked := v.left[l.Path]
		if !looked {
			m = filler(l.Page.Shape)
			v.left[l.Path] = m
		}
		if m == "" || writtenRe.MatchString(l.Path) { // a post may be about it, or a reader may have typed it
			continue
		}
		pages = append(pages, l.Path)
		for _, w := range l.Page.Shape.Words {
			if fillerRe.MatchString(w.Text) {
				spots++
			}
		}
		if k := strings.ToLower(m); !seen[k] {
			seen[k] = true
			words = append(words, m)
		}
	}
	if len(pages) > 0 {
		// one sample line on every page of a kind is a part they share, often one the styles keep hidden
		// (allbirds.com). Styles aren't read here, so it is a maybe and never the answer
		conf := "high"
		if len(words) == 1 && len(pages) > 2 && spots == len(pages) && !contains(pages, "/") {
			conf = "low"
			for _, p := range pages { // a second reading can confirm it, never clear it
				if d.in.Meant[p].Left {
					conf = "medium"
				}
			}
		}
		say("W13", "", conf, pages, vars{"quotes": quotes(words, 3)}, words, Fact{"Still on the page: " + quotes(words, 3), SrcCheck})
	}
	var dead []string
	seen = map[string]bool{}
	for _, a := range v.home.Page.Shape.Acts { // the same words lead somewhere elsewhere on the page: a menu that opens
		if a.Href != "#" && a.Href != "" {
			seen[a.Text] = true
		}
	}
	for _, a := range v.home.Page.Shape.Acts {
		// "#" is normal on a menu or a filter that code listens to. Asked to open in a new tab, it can
		// only open the same page again
		if a.Href == "#" && a.Blank && a.Text != "" && !seen[a.Text] && !openerRe.MatchString(a.Look) {
			seen[a.Text] = true
			dead = append(dead, a.Text)
		}
	}
	if len(dead) >= 2 {
		say("W14", "", "high", []string{"/"}, vars{"n": fmt.Sprint(len(dead)), "quotes": quotes(dead, 3)}, dead[:min(len(dead), 6)], Fact{"Links with no address: " + quotes(dead, 5), SrcCheck})
	}
	// links to other sites that open nothing
	if len(d.in.Dead) > 0 {
		var names, pages []string
		var ev []Fact
		for _, x := range d.in.Dead {
			h := bare(hostOnly(hostName(x.URL)))
			if names = append(names, either(x.Text, h)); !contains(pages, x.On) {
				pages = append(pages, x.On)
			}
			ev = append(ev, Fact{map[string]string{"gone": h + " no longer exists", "missing": clip(strings.TrimPrefix(x.URL, "https://"), 90) + " answers “not found”"}[x.Problem], SrcCheck})
		}
		say("W17", "", "high", pages, vars{"n": fmt.Sprint(len(names)), "quotes": quotes(names, 3), "links": map[bool]string{true: "link to another site", false: "links to other sites"}[len(names) == 1], "lead": map[bool]string{true: "leads", false: "lead"}[len(names) == 1]}, names[:min(len(names), 6)], ev...)
	}
	// an icon for a profile that opens the social site itself
	var where []string
	var ev []Fact
	seen = map[string]bool{}
	for _, a := range v.home.Page.Shape.Acts {
		// "I work at GitHub" may well link to github.com: only where a site keeps its own profiles
		if a.In != "header" && a.In != "nav" && a.In != "footer" {
			continue
		}
		if name, opens := nowhere(a.Href, d.in.Host); name != "" && !seen[name] {
			seen[name] = true
			where = append(where, name)
			ev = append(ev, Fact{"The " + name + " link opens " + opens, SrcCheck})
		}
	}
	if len(where) > 0 {
		say("W18", "", "high", nil, vars{"names": list(where), "links": map[bool]string{true: "link opens", false: "links open"}[len(where) == 1]}, where, ev...)
	}
	for _, w := range v.home.Page.Shape.Words {
		if m := yearRe.FindStringSubmatch(w.Text); m != nil {
			if sinceRe.MatchString(w.Text) || shortRange.MatchString(w.Text) { // "2018 to present" and "2015—26" are up to date
				break
			}
			if y := 0; m[1] != "" {
				fmt.Sscan(m[1], &y)
				if y > 1990 && d.in.Now.Year()-y >= 2 {
					say("W15", "", "low", []string{"/"}, vars{"quote": "“" + m[1] + "”"}, []string{m[0]}, Fact{"In the footer: “" + clip(m[0], 60) + "”", SrcCheck})
				}
			}
			break
		}
	}
}

func quotes(xs []string, n int) string {
	var q []string
	for _, x := range xs {
		if x != "" {
			q = append(q, "“"+clip(x, 60)+"”")
		}
	}
	if len(q) > n {
		return strings.Join(q[:n], ", ") + fmt.Sprintf(" and %d more", len(q)-n)
	}
	return list(q)
}

func either(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}
