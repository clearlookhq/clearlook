package sharecards

import (
	"fmt"
	"strings"
	"time"
)

/* The few words on a card, in the owner's language. Anything we don't have reads in English, with
 * that language's own separators. Labels are names over a number ("Visitors"), never sentences, so
 * no language needs its plurals worked out. */

type words struct{ lang string }

// Languages a card's words come in
var Languages = []string{"en", "fr", "pt", "es", "ar"}

// langOf reads "fr-CI" as fr
func langOf(tag string) string {
	tag = strings.ToLower(strings.TrimSpace(tag))
	if i := strings.IndexAny(tag, "-_"); i > 0 {
		tag = tag[:i]
	}
	if len(tag) < 2 || len(tag) > 3 || strings.Trim(tag, "abcdefghijklmnopqrstuvwxyz") != "" {
		return "en"
	}
	return tag
}

// the order of each row is Languages'
var table = map[string][5]string{
	"visitors":        {"Visitors", "Visiteurs", "Visitantes", "Visitantes", "الزوار"},
	"visits":          {"Visits", "Visites", "Visitas", "Visitas", "الزيارات"},
	"pageviews":       {"Pageviews", "Pages vues", "Páginas vistas", "Páginas vistas", "مشاهدات الصفحات"},
	"ai":              {"Visitors from AI", "Visiteurs venus de l’IA", "Visitantes vindos de IA", "Visitantes desde IA", "زوار من الذكاء الاصطناعي"},
	"contacts":        {"Contact taps", "Prises de contact", "Toques de contato", "Toques de contacto", "نقرات التواصل"},
	"whatsapp":        {"WhatsApp taps", "Clics WhatsApp", "Toques no WhatsApp", "Toques en WhatsApp", "نقرات واتساب"},
	"countries":       {"Countries", "Pays", "Países", "Países", "الدول"},
	"states":          {"States", "États", "Estados", "Estados", "الولايات"},
	"regions":         {"Regions", "Régions", "Regiões", "Regiones", "المناطق"},
	"revenue":         {"Revenue", "Chiffre d’affaires", "Receita", "Ingresos", "الإيرادات"},
	"customers":       {"Paying customers", "Clients payants", "Clientes pagantes", "Clientes de pago", "عملاء دفعوا"},
	"payments":        {"Sales", "Ventes", "Vendas", "Ventas", "المبيعات"},
	"installs":        {"App installs", "Installations", "Instalações", "Instalaciones", "تثبيت التطبيق"},
	"goal":            {"Goals reached", "Objectifs atteints", "Metas atingidas", "Objetivos logrados", "الأهداف المحققة"},
	"steady":          {"steady", "stable", "estável", "estable", "مستقر"},
	"down":            {"down %s", "en baisse de %s", "queda de %s", "baja del %s", "انخفاض %s"},
	"other":           {"Other", "Autres", "Outros", "Otros", "أخرى"},
	"direct":          {"Direct", "Direct", "Direto", "Directo", "مباشر"},
	"verified":        {"Verified by Clearlook", "Vérifié par Clearlook", "Verificado por Clearlook", "Verificado por Clearlook", "موثّق من Clearlook"},
	"made":            {"Made with Clearlook", "Fait avec Clearlook", "Feito com Clearlook", "Hecho con Clearlook", "صُنع باستخدام Clearlook"},
	"sample":          {"Sample data", "Données d’exemple", "Dados de exemplo", "Datos de ejemplo", "بيانات تجريبية"},
	"today":           {"Today so far", "Aujourd’hui, en cours", "Hoje até agora", "Hoy hasta ahora", "اليوم حتى الآن"},
	"last_days":       {"Last %d days", "%d derniers jours", "Últimos %d dias", "Últimos %d días", "آخر %d يومًا"},
	"this_week":       {"This week so far", "Cette semaine, en cours", "Esta semana até agora", "Esta semana hasta ahora", "هذا الأسبوع حتى الآن"},
	"last_week":       {"Last week", "La semaine dernière", "Semana passada", "Semana pasada", "الأسبوع الماضي"},
	"so_far":          {"%s so far", "%s, en cours", "%s até agora", "%s hasta ahora", "%s حتى الآن"},
	"all":             {"All time", "Depuis le début", "Desde o início", "Desde el inicio", "منذ البداية"},
	"to":              {"%s to %s", "du %s au %s", "%s a %s", "%s a %s", "%s إلى %s"},
	"since":           {"Since %s", "Depuis le %s", "Desde %s", "Desde el %s", "منذ %s"},
	"vs_days":         {"vs the %d days before", "par rapport aux %d jours d’avant", "vs os %d dias antes", "frente a los %d días previos", "مقارنة بالأيام الـ%d السابقة"},
	"vs_yesterday":    {"vs yesterday by this time", "par rapport à hier, même heure", "vs ontem a esta hora", "frente a ayer a esta hora", "مقارنة بأمس في مثل هذا الوقت"},
	"vs_same":         {"vs the same days of %s", "par rapport aux mêmes jours, %s", "vs os mesmos dias de %s", "frente a los mismos días de %s", "مقارنة بالأيام نفسها من %s"},
	"vs_week":         {"vs the week before", "par rapport à la semaine d’avant", "vs a semana anterior", "frente a la semana previa", "مقارنة بالأسبوع السابق"},
	"vs_week_same":    {"vs the same days last week", "par rapport aux mêmes jours", "vs os mesmos dias da semana passada", "frente a los mismos días", "مقارنة بالأيام نفسها الأسبوع الماضي"},
	"vs":              {"vs %s", "par rapport à %s", "vs %s", "frente a %s", "مقارنة بـ%s"},
	"busiest_year":    {"Busiest week this year", "Meilleure semaine de l’année", "Melhor semana do ano", "Mejor semana del año", "أنشط أسبوع هذا العام"},
	"above_every":     {"More than any week this year", "Plus que toute autre semaine de l’année", "Mais que qualquer semana do ano", "Más que cualquier semana del año", "أكثر من أي أسبوع هذا العام"},
	"in_days":         {"in %d days", "en %d jours", "em %d dias", "en %d días", "خلال %d يومًا"},
	"n_days":          {"%d days", "%d jours", "%d dias", "%d días", "%d يومًا"},
	"one_day":         {"1 day", "1 jour", "1 dia", "1 día", "يوم واحد"},
	"took":            {"Time it took", "Temps qu’il a fallu", "Tempo que levou", "Tiempo que tomó", "المدة"},
	"in_one_day":      {"in one day", "en un jour", "em um dia", "en un día", "في يوم واحد"},
	"reached_on":      {"Reached on %s", "Atteint le %s", "Atingido em %s", "Alcanzado el %s", "تحقق في %s"},
	"best_day":        {"Best day", "Meilleur jour", "Melhor dia", "Mejor día", "أفضل يوم"},
	"of_sales_from":   {"of sales from %s", "des ventes via %s", "das vendas via %s", "de las ventas desde %s", "من المبيعات عبر %s"},
	"top_sources":     {"Where sales came from", "D’où viennent les ventes", "De onde vieram as vendas", "De dónde vinieron las ventas", "مصدر المبيعات"},
	"first_sale":      {"First sale", "Première vente", "Primeira venda", "Primera venta", "أول عملية بيع"},
	"year":            {"Year in review", "Bilan de l’année", "Retrospectiva do ano", "Resumen del año", "حصاد العام"},
	"on_launch":       {"%s on launch day", "%s, jour du lancement", "%s no dia do lançamento", "%s el día del lanzamiento", "%s في يوم الإطلاق"},
	"launch":          {"Launch day", "Jour du lancement", "Dia do lançamento", "Día del lanzamiento", "يوم الإطلاق"},
	"most_from":       {"Most came from %s", "Surtout depuis %s", "A maioria veio de %s", "La mayoría llegó desde %s", "أغلبهم من %s"},
	"after_opening":   {"%d days after the first visit", "%d jours après la première visite", "%d dias após a primeira visita", "%d días después de la primera visita", "بعد %d يومًا من أول زيارة"},
	"after_opening_1": {"One day after the first visit", "Un jour après la première visite", "Um dia após a primeira visita", "Un día después de la primera visita", "بعد يوم واحد من أول زيارة"},
	"uptime":          {"Uptime", "Disponibilité", "Disponibilidade", "Disponibilidad", "وقت التشغيل"},
	"uptime_of":       {"Uptime of %s", "Disponibilité de %s", "Disponibilidade de %s", "Disponibilidad de %s", "وقت تشغيل %s"},
	"never_down":      {"Not one outage", "Pas une seule panne", "Nenhuma queda", "Ni una sola caída", "دون أي انقطاع"},
	"days_up":         {"%d days without an outage", "%d jours sans panne", "%d dias sem quedas", "%d días sin caídas", "%d يومًا دون انقطاع"},
	"crash_free":      {"Crash-free users", "Utilisateurs sans plantage", "Usuários sem falhas", "Usuarios sin fallos", "مستخدمون دون أعطال"},
	"busiest_month":   {"Busiest month", "Meilleur mois", "Melhor mês", "Mejor mes", "أنشط شهر"},
	"top_country":     {"Top country", "Premier pays", "País nº 1", "País nº 1", "الدولة الأولى"},
	"top_source":      {"Top source", "Première source", "Principal origem", "Fuente principal", "المصدر الأول"},
	"top_page":        {"Top page", "Page la plus vue", "Página mais vista", "Página más vista", "الصفحة الأكثر زيارة"},
	"top_ai":          {"Top AI assistant", "Premier assistant IA", "Principal assistente de IA", "Principal asistente de IA", "أول مساعد ذكي"},
	"home_page":       {"Home page", "Page d’accueil", "Página inicial", "Página de inicio", "الصفحة الرئيسية"},
	"pct_visitors":    {"%d%% of visitors", "%d %% des visiteurs", "%d%% dos visitantes", "%d%% de los visitantes", "%d%% من الزوار"},
	"thank_you":       {"Thank you", "Merci", "Obrigado", "Gracias", "شكرًا"},
	"for_visiting":    {"to everyone who came", "à tous nos visiteurs", "a todos que vieram", "a todos los que vinieron", "لكل من زارنا"},
	"weekly":          {"Weekly recap", "Bilan de la semaine", "Resumo da semana", "Resumen semanal", "ملخص الأسبوع"},
	"milestone":       {"Milestone", "Cap franchi", "Marco", "Hito", "إنجاز"},
	"growth":          {"Growth", "Croissance", "Crescimento", "Crecimiento", "النمو"},
	"customer_proof":  {"From our customers", "Avec nos clients", "Com nossos clientes", "Con nuestros clientes", "مع عملائنا"},
}

func (w *words) at() int {
	for i, l := range Languages {
		if l == w.lang {
			return i
		}
	}
	return 0
}

func (w *words) t(key string) string {
	if r, ok := table[key]; ok {
		return r[w.at()]
	}
	return key
}

func (w *words) f(key string, a ...any) string { return fmt.Sprintf(w.t(key), a...) }

func (w *words) rtl() bool { return Languages[w.at()] == "ar" }

var months = [5][12]string{
	{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"},
	{"janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août", "septembre", "octobre", "novembre", "décembre"},
	{"janeiro", "fevereiro", "março", "abril", "maio", "junho", "julho", "agosto", "setembro", "outubro", "novembro", "dezembro"},
	{"enero", "febrero", "marzo", "abril", "mayo", "junio", "julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"},
	{"يناير", "فبراير", "مارس", "أبريل", "مايو", "يونيو", "يوليو", "أغسطس", "سبتمبر", "أكتوبر", "نوفمبر", "ديسمبر"},
}

// one letter a day, Monday first; Arabic uses each day's own letter
var days = [5][7]string{
	{"M", "T", "W", "T", "F", "S", "S"}, {"L", "M", "M", "J", "V", "S", "D"}, {"S", "T", "Q", "Q", "S", "S", "D"}, {"L", "M", "X", "J", "V", "S", "D"}, {"ن", "ث", "ر", "خ", "ج", "س", "ح"},
}

// count fills a line that counts days. Arabic's word for day changes with the number
func (w *words) count(k string, n int) string {
	s := w.f(k, n)
	if w.lang == "ar" {
		if n >= 3 && n <= 10 {
			s = strings.Replace(s, "يومًا", "أيام", 1)
		} else if n >= 100 {
			s = strings.Replace(s, "يومًا", "يوم", 1)
		}
	}
	return s
}

// inLine is a month or quarter inside a sentence: only English keeps its capital
func (w *words) inLine(s string) string {
	if w.at() == 0 || len(s) < 2 || s[0] >= 'A' && s[0] <= 'Z' && !(s[1] >= 'a' && s[1] <= 'z' || s[1] > 127) {
		return s
	}
	r := []rune(s)
	return strings.ToLower(string(r[:1])) + string(r[1:])
}

func (w *words) month(t time.Time) string {
	m := months[w.at()][t.Month()-1]
	r := []rune(m)
	return strings.ToUpper(string(r[:1])) + string(r[1:])
}

// date: 14 Dec in English, 14 décembre where short months need a full stop
func (w *words) date(t time.Time) string {
	m := months[w.at()][t.Month()-1]
	if w.at() == 0 && len(m) > 4 {
		m = m[:3]
	}
	return fmt.Sprintf("%d %s", t.Day(), m)
}

func (w *words) fullDate(t time.Time) string {
	return fmt.Sprintf("%d %s %d", t.Day(), months[w.at()][t.Month()-1], t.Year())
}

// monthLetter is a month under its bar: one letter where that is the custom
func (w *words) monthLetter(t time.Time) string {
	r := []rune(months[w.at()][t.Month()-1])
	if w.rtl() {
		return string(r)
	}
	return strings.ToUpper(string(r[:1]))
}

func (w *words) weekday(t time.Time) string { return days[w.at()][(int(t.Weekday())+6)%7] }
