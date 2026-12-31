package diagnosis

import "testing"

// a template's words, in the languages we know well enough to say so
func TestWaitingInOtherLanguages(t *testing.T) {
	for _, s := range []string{"Bientôt disponible", "En construction", "À venir", "Próximamente", "En construcción", "Em breve", "Em construção", "Demnächst", "In Arbeit", "Im Aufbau", "Prossimamente", "In costruzione", "Binnenkort", "Constructing 01"} {
		if !waitingRe.MatchString(s) {
			t.Errorf("%q is a page waiting for its words", s)
		}
	}
	for _, s := range []string{"Bientôt vingt ans de métier", "Nous sommes en construction durable", "Muy pronto supimos que funcionaba", "In Arbeit und Freizeit", "Em breve história", "L'arte in costruzione dal 1960"} {
		if waitingRe.MatchString(s) {
			t.Errorf("%q is a sentence", s)
		}
	}
	for _, s := range []string{"Votre texte ici", "Tu texto aquí", "Seu texto aqui", "Ihr Text hier", "Il tuo testo qui"} {
		if !fillerRe.MatchString(s) {
			t.Errorf("%q came with the template", s)
		}
	}
}

// allbirds.com: one sample line in a part shared by its collections, which its styles never show
func TestOneSharedSampleLineIsAMaybe(t *testing.T) {
	line := "Lorem ipsum dolor sit amet, consectetur adipiscing elit."
	page := func(path string, lines int) Looked {
		s := &Shape{}
		for range lines {
			s.Words = append(s.Words, Words{Text: line})
		}
		return Looked{Path: path, Page: &Page{Shape: s}}
	}
	for _, c := range []struct {
		home, lines int
		want        string
	}{{0, 1, "low"}, {1, 1, "high"}, {0, 2, "high"}} {
		v := &siteView{left: map[string]string{}}
		for _, l := range []Looked{page("/", c.home), page("/a", c.lines), page("/b", c.lines), page("/c", c.lines)} {
			v.pages = append(v.pages, &l)
		}
		v.home = v.pages[0]
		got := ""
		(&diag{in: &Input{}}).unfinished(v, func(id, _, conf string, _ []string, _ vars, _ []string, _ ...Fact) {
			if id == "W13" {
				got = conf
			}
		})
		if got != c.want {
			t.Errorf("%+v: %q", c, got)
		}
	}
}
