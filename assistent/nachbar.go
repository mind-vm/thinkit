package assistent

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Neben einem richtigen Betrag stand manchmal der falsche Monat, Tag oder Empfänger: 6.530,14 € (März), obwohl das der Juli
// war. Deshalb sucht nachbarn den Betrag in den Ergebnissen. Steht er dort in einer Zeile mit Name, Monat oder Tag, muss
// das zu dem passen, was die Antwort daneben nennt.

// zeile ist ein Datensatz aus einem Ergebnis, auf das gekürzt, was sich vergleichen lässt.
type zeile struct{ firma, monat, tag, zweck string }

// zeilen ordnet Beträge in Cent ihren Datensätzen zu.
type zeilen struct {
	je     map[int64][]zeile
	firmen map[string]bool // ohne Rechtsform
	alle   []zeile         // die mit einem Tag und einem Betrag, für die letzte und die erste
	// monate sind die Monate mit Zahlungen, je Übersicht. Eine Übersicht nennt auch die ohne.
	monate []map[int]bool
	// posten sind einzelne Zahlungen nach Cent. spitzen sind die größte und die kleinste jeder Auswahl, die jemand meinen kann.
	posten  map[int64][]zeile
	spitzen [2]map[int64]zeile
	// imMonat sind die Spitzen eines Monats. Sie zählen nur, wenn der Satz ihn nennt: Eine Miete ist in jedem Monat die größte.
	imMonat  [2]map[int64][]zeile
	schnitte schnitte
	anzahlen anzahlen
}

const gross, klein = 0, 1

func (z *zeilen) spitze(art int, c int64, s zeile) {
	if z.spitzen[art] == nil {
		z.spitzen[art] = map[int64]zeile{}
	}
	z.spitzen[art][c] = s
}

// auswahlen merkt sich die Spitzen einer Liste: im Ganzen und je Firma, Kategorie, Monat und Richtung.
func (z *zeilen) auswahlen(l []any) {
	type punkt struct {
		c int64
		s zeile
	}
	type menge struct {
		summe  int64
		anzahl int
		monate map[string]bool
	}
	je, mengen := map[string][2]punkt{}, map[string]*menge{}
	for _, y := range l {
		x, _ := y.(map[string]any)
		b, ok := x["betrag"].(float64)
		s := alsZeile(x)
		if !ok || b == 0 || len(s.tag) != 10 {
			continue
		}
		p := punkt{int64(math.Round(math.Abs(b) * 100)), s}
		kategorie, _ := x["kategorie"].(string)
		richtung := strconv.FormatBool(b < 0)
		for _, k := range []string{"", "f" + s.firma, "k" + kategorie, "monat" + s.tag[:7], "monatf" + s.firma + s.tag[:7], "monatk" + kategorie + s.tag[:7]} {
			for _, k := range []string{k, k + richtung} {
				m, da := je[k]
				if !da || p.c > m[gross].c {
					m[gross] = p
				}
				if !da || p.c < m[klein].c {
					m[klein] = p
				}
				je[k] = m
				if strings.HasPrefix(k, "monat") {
					continue
				}
				if mengen[k] == nil {
					mengen[k] = &menge{monate: map[string]bool{}}
				}
				x := mengen[k]
				x.summe, x.anzahl, x.monate[s.tag[:7]] = x.summe+int64(math.Round(b*100)), x.anzahl+1, true
			}
		}
	}
	for _, x := range mengen {
		z.schnitte.liste(x.summe, x.anzahl, x.monate)
		z.anzahlen.merke(float64(x.summe)/100, x.anzahl)
	}
	for k, m := range je {
		for art, p := range m {
			if strings.HasPrefix(k, "monat") {
				if z.imMonat[art] == nil {
					z.imMonat[art] = map[int64][]zeile{}
				}
				z.imMonat[art][p.c] = append(z.imMonat[art][p.c], p.s)
				continue
			}
			z.spitze(art, p.c, p.s)
		}
	}
}

func alsZeile(x map[string]any) zeile {
	text := func(k string) string { s, _ := x[k].(string); return s }
	s := zeile{monat: text("monat"), tag: text("tag"), zweck: text("zweck")}
	if n := text("name"); rechtsform.MatchString(n) {
		s.firma = rechtsform.ReplaceAllString(n, "")
	}
	return s
}

var rechtsform = regexp.MustCompile(`\s+(?:GmbH|AG|KG|SE|UG|OHG|GbR|e\. ?V\.|eG|mbH|Ltd|Inc|B\.V\.|S\.A\.)(?:\s.*)?$`)

// lies nimmt ein Ergebnis auf. Ein name ohne Rechtsform ist keine Firma, sondern etwa die Kategorie "Versand und Fracht".
func (z *zeilen) lies(x any) {
	switch x := x.(type) {
	case []any:
		z.auswahlen(x)
		for _, y := range x {
			z.lies(y)
		}
	case map[string]any:
		s := alsZeile(x)
		if z.je == nil {
			z.je, z.firmen, z.posten = map[int64][]zeile{}, map[string]bool{}, map[int64][]zeile{}
		}
		for art, k := range []string{"groesste", "kleinste"} {
			if y, ok := x[k].(map[string]any); ok {
				if b, ok := y["betrag"].(float64); ok {
					z.spitze(art, int64(math.Round(math.Abs(b)*100)), alsZeile(y))
				}
			}
		}
		if s.firma != "" {
			z.firmen[s.firma] = true
		}
		if a, ok := x["summe"].(float64); ok {
			if n, ok := x["anzahl"].(float64); ok {
				z.anzahlen.merke(a, int(n))
			}
		}
		if a, ok := x["schnitt"].(float64); ok {
			if b, ok := x["schnitt_je_monat"].(float64); ok {
				z.schnitte.merke(a, b)
			}
		}
		if l, ok := x["monate"].([]any); ok && x["monate_ohne"] != nil {
			da := map[int]bool{}
			for _, y := range l {
				m, _ := y.(map[string]any)
				s, _ := m["monat"].(string)
				da[zeile{monat: s}.im()] = true
			}
			z.monate = append(z.monate, da)
		}
		if b, ok := x["betrag"].(float64); ok && len(s.tag) == 10 {
			z.alle = append(z.alle, s)
			c := int64(math.Round(math.Abs(b) * 100))
			z.posten[c] = append(z.posten[c], s)
		}
		for _, y := range x {
			if b, ok := y.(float64); ok && b != 0 && math.Abs(b) < 1e12 && s != (zeile{}) {
				c := int64(math.Round(math.Abs(b) * 100))
				if !slices.Contains(z.je[c], s) {
					z.je[c] = append(z.je[c], s)
				}
			}
			z.lies(y)
		}
	}
}

var (
	jederBetrag = regexp.MustCompile(`(?:^|[^\d.,])((?:\d{1,3}(?:\.\d{3})+|\d+),\d{2}|\d{1,3}(?:\.\d{3})+)\**\s*(?:€|EUR\b|Euro\b)`)
	monatIn     = regexp.MustCompile(`\b(Januar|Februar|März|April|Mai|Juni|Juli|August|September|Oktober|November|Dezember|Jan|Feb|Mär|Apr|Jun|Jul|Aug|Sept|Sep|Okt|Nov|Dez)\b|\b(0?[1-9]|1[0-2])/20\d{2}\b|\b20\d{2}-(0[1-9]|1[0-2])\b`)
	// Was gleich hinter dem Betrag steht, gehört zu ihm: (März), am 10.03.2026.
	monatDahinter = regexp.MustCompile(`^\s*\((?:im\s+)?(\pL+|\d\d?/20\d\d|20\d\d-\d\d)(?:\s+20\d\d)?\)`)
	tagDahinter   = regexp.MustCompile(`^\s*(?:brutto\s+)?am\s+(\d{1,2}\.\d{1,2}\.(?:20\d\d)?)`)
	satzende      = regexp.MustCompile(`[^\d\s][.!?]\s+|\n|;`)
	zitat         = regexp.MustCompile(`„[^“”"\n]*[“”"]`)
	verweisZiel   = regexp.MustCompile(`\]\([^)\n]*\)`)
)

func monatsnummer(m []string) int {
	if m[1] == "" {
		n, _ := strconv.Atoi(m[2] + m[3])
		return n
	}
	kurz := string([]rune(m[1])[:3])
	return slices.IndexFunc(strings.Split(monate, "|"), func(x string) bool { return strings.HasPrefix(x, kurz) }) + 1
}

// im sagt, in welchem Monat das war, 0: Das steht nicht da.
func (s zeile) im() int {
	x := s.monat
	if x == "" {
		x = s.tag
	}
	if len(x) < 7 || x[4] != '-' {
		return 0
	}
	n, _ := strconv.Atoi(x[5:7])
	return n
}

// zu findet die Datensätze eines Betrags. Ohne Cent darf er gerundet oder abgeschnitten sein.
func (z *zeilen) zu(betrag string) []zeile {
	c := cent(betrag)
	if len(c) == 0 {
		return nil
	}
	if strings.Contains(betrag, ",") {
		return z.je[c[0]]
	}
	if c[0]%100_00 == 0 { // rund 5.500 €
		return nil
	}
	var out []zeile
	for x := c[0] - 50; x < c[0]+100; x++ {
		out = append(out, z.je[x]...)
	}
	return out
}

// nachbarn nennt Beträge der Antwort, neben denen etwas Falsches steht, mit dem Richtigen.
func (z *zeilen) nachbarn(antwort string) []string { return z.pruefe(antwort, false) }

// pruefe mit streng nennt nur, was eindeutig zum Betrag gehört. Ein Fehlalarm kostet das Modell einen Versuch, die Person
// aber das Vertrauen: In "11 Raten von 4.083 € bis 5.118 €, die größte im April" gehört der April nur zu einem der beiden.
func (z *zeilen) pruefe(antwort string, streng bool) (out []string) {
	if len(z.je) == 0 {
		return nil
	}
	antwort = verweisZiel.ReplaceAllString(zitat.ReplaceAllString(ohneCode(antwort), ""), "]")
	for antwort != "" {
		satz := antwort
		if i := satzende.FindStringIndex(antwort); i != nil {
			satz = antwort[:i[1]]
		}
		antwort = antwort[len(satz):]
		sage := func(s string) {
			if s != "" && !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
		sage(z.leereMonate(satz))
		sage(z.letzte(satz))
		for _, x := range slices.Concat(z.groesste(satz), z.schnitte.falsch(satz), z.anzahlen.falsch(satz)) {
			sage(x)
		}
		for _, i := range jederBetrag.FindAllStringSubmatchIndex(satz, -1) {
			l := z.zu(satz[i[2]:i[3]])
			if len(l) == 0 {
				// 29155 ohne Nachkommastellen hält das Modell manchmal für Cent.
				if c := cent(satz[i[2]:i[3]]); len(c) == 1 && c[0]%100 != 0 && len(z.je[c[0]*100]) > 0 {
					sage(satz[i[2]:i[3]] + " € ist hundertmal zu klein, die Beträge sind schon in Euro: " + alsZahl(float64(c[0]), 2, "€"))
				}
				continue
			}
			if was, statt := z.passt(satz, strings.TrimLeft(satz[i[1]:], "*"), l, streng); was != "" {
				sage(satz[i[2]:i[3]] + " € gehört zu " + was + ", nicht zu " + statt)
			}
		}
	}
	return out
}

const einMonat = `(?:Januar|Februar|März|April|Mai|Juni|Juli|August|September|Oktober|November|Dezember)(?:\s+20\d\d)?`

var (
	// Eine Aufzählung endet auf "und": Bei "bis November, im Dezember floss nichts" ist nur der Dezember gemeint.
	monatsliste = `(?:(?:` + einMonat + `,\s*)*` + einMonat + `,?\s+(?:und|sowie|oder)\s+(?:im\s+)?)?` + einMonat
	keinGeld    = `(?:kein(?:e|en)?\s+(?:Geld|Zahlung|Zahlungen|Buchung|Buchungen|Umsatz|Umsätze)|nichts)\b`
	leerDanach  = regexp.MustCompile(`(` + monatsliste + `)\s+(?:\pL+\s+){1,4}?` + keinGeld)
	leerDavor   = regexp.MustCompile(keinGeld + `\s+(?:an\s+\pL+\s+)?(?:im|in|für)\s+(` + monatsliste + `)`)
	letzteIn    = regexp.MustCompile(`(?i)\b(?:letzte[nr]?|zuletzt|jüngste[nr]?)\b`)
	ersteIn     = regexp.MustCompile(`(?i)\b(?:erste[nr]?|zuerst|älteste[nr]?)\b`)
	andere      = regexp.MustCompile(`(?i)\b(?:vorletzte|größte|höchste|kleinste|niedrigste|bis|seit)`)
)

// leereMonate findet Monate, in denen laut Antwort kein Geld floss, obwohl jede Übersicht dort Zahlungen hat.
func (z *zeilen) leereMonate(satz string) string {
	if len(z.monate) == 0 {
		return ""
	}
	for _, m := range slices.Concat(leerDanach.FindAllStringSubmatch(satz, -1), leerDavor.FindAllStringSubmatch(satz, -1)) {
		for _, x := range monatIn.FindAllStringSubmatch(m[1], -1) {
			if n := monatsnummer(x); !slices.ContainsFunc(z.monate, func(da map[int]bool) bool { return !da[n] }) {
				return "im " + x[0] + " gab es Zahlungen"
			}
		}
	}
	return ""
}

// letzte prüft die letzte und die erste Zahlung. Eine Miete ist jeden Monat gleich hoch, ihr Betrag sagt nicht, welche es war.
func (z *zeilen) letzte(satz string) string {
	letzte, erste := letzteIn.MatchString(satz), ersteIn.MatchString(satz)
	genannt := slices.DeleteFunc(tageIn(satz, true), func(t tag) bool { return t.jahr == 0 })
	if letzte == erste || len(genannt) != 1 || andere.MatchString(satz) { // beide in einem Satz lassen sich nicht zuordnen
		return ""
	}
	var l []zeile
	if b := jederBetrag.FindAllStringSubmatch(satz, -1); len(b) == 1 {
		l = z.zu(b[0][1])
	} else if len(b) == 0 {
		for _, s := range z.alle {
			if s.firma != "" && strings.Contains(satz, s.firma) {
				l = append(l, s)
			}
		}
	}
	l = slices.DeleteFunc(slices.Clone(l), func(s zeile) bool { return len(s.tag) != 10 })
	// Nur wenn der genannte Tag überhaupt eine dieser Zahlungen ist, geht es um sie.
	hier := genannt[0]
	iso := time.Date(hier.jahr, time.Month(hier.monat), hier.tag, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
	if !slices.ContainsFunc(l, func(s zeile) bool { return s.tag == iso }) {
		return ""
	}
	tage := make([]string, len(l))
	for i, s := range l {
		tage[i] = s.tag
	}
	soll, was := slices.Max(tage), "letzte"
	if erste {
		soll, was = slices.Min(tage), "erste"
	}
	if soll == iso {
		return ""
	}
	return "die " + was + " war am " + lesbar(soll) + ", nicht am " + hier.String()
}

var (
	spitzeIn = regexp.MustCompile(`(?i)(?:^|[^\pL])(?:(größte|höchste|teuerste)|(kleinste|niedrigste|geringste|günstigste))[nrs]?(?:[^\pL]|$)`)
	// Davon ist die Summe die größte und keine Zahlung.
	summeIn = regexp.MustCompile(`(?i)monat|anteil|lieferant|empfänger|kunde|partner|summe|quartal|block|kategorie|anstieg|unterschied|differenz`)
)

// groesste prüft die größte und die kleinste Zahlung. Statt ihrer steht manchmal die erste oder die letzte da.
func (z *zeilen) groesste(satz string) (out []string) {
	genannt := monatIn.FindAllStringSubmatch(satz, -1)
	stellen := spitzeIn.FindAllStringSubmatchIndex(satz, -1)
	for i, m := range stellen {
		art, wort, mehr := gross, "größte", "größer"
		if m[2] < 0 {
			art, wort, mehr = klein, "kleinste", "kleiner"
		}
		ende := len(satz)
		if i+1 < len(stellen) {
			ende = stellen[i+1][0]
		}
		if strings.HasSuffix(satz[:m[0]], " am") { // im November am höchsten
			continue
		}
		// 7.243 € (kleinste Zahlung) bis 10.360 €: Was hinter der Klammer steht, gehört nicht dazu.
		if k := strings.IndexAny(satz[m[1]-1:ende], "()"); k >= 0 && satz[m[1]-1+k] == ')' {
			ende = m[1] - 1 + k
		}
		b := jederBetrag.FindStringSubmatchIndex(satz[m[1]-1 : ende])
		if b == nil || summeIn.MatchString(satz[m[1]-1:m[1]-1+b[0]]) {
			continue
		}
		betrag := satz[m[1]-1+b[2] : m[1]-1+b[3]]
		von := cent(betrag)
		if len(von) == 0 || !strings.Contains(betrag, ",") && von[0]%100_00 == 0 {
			continue
		}
		bis := von[0] + 1
		if !strings.Contains(betrag, ",") { // gerundet oder abgeschnitten
			von[0], bis = von[0]-50, von[0]+100
		}
		var hier []zeile
		stimmt := false
		for c := von[0]; c < bis; c++ {
			hier = append(hier, z.posten[c]...)
			// "niedrigster: November mit 14.102,00 €" meint den Monat, auch wenn darin nur eine Zahlung war.
			if strings.HasSuffix(strings.TrimRight(strings.ToLower(satz[m[0]:m[1]]), " :*"), "ster") {
				stimmt = stimmt || slices.ContainsFunc(z.je[c], func(s zeile) bool { return s.tag == "" && s.monat != "" })
			}
			_, ok := z.spitzen[art][c]
			stimmt = stimmt || ok || slices.ContainsFunc(z.imMonat[art][c], func(s zeile) bool {
				return slices.ContainsFunc(genannt, func(m []string) bool { return monatsnummer(m) == zeile{monat: s.tag}.im() })
			})
		}
		if stimmt || len(hier) == 0 {
			continue
		}
		// Die äußerste derselben Firma, sonst von allen.
		var soll int64
		var s zeile
		for _, gleich := range []bool{true, false} {
			for c, x := range z.spitzen[art] {
				if gleich && x.firma != hier[0].firma {
					continue
				}
				if art == gross && c >= bis && c > soll || art == klein && c < von[0] && (soll == 0 || c < soll) {
					soll, s = c, x
				}
			}
			if soll != 0 {
				break
			}
		}
		if soll != 0 {
			out = append(out, betrag+" € ist nicht die "+wort+" Zahlung, "+mehr+" ist "+alsZahl(float64(soll)/100, 2, "€")+" am "+lesbar(s.tag))
		}
	}
	return out
}

// passt prüft einen Betrag. Es reicht, wenn einer seiner Datensätze passt oder das Richtige irgendwo im Satz steht.
func (z *zeilen) passt(satz, danach string, l []zeile, streng bool) (was, statt string) {
	eindeutig := !streng || len(jederBetrag.FindAllString(satz, 2)) == 1
	alle := func(f func(zeile) bool) bool { return !slices.ContainsFunc(l, func(s zeile) bool { return !f(s) }) }
	if m := tagDahinter.FindStringSubmatch(danach); m != nil && alle(func(s zeile) bool { return s.tag != "" }) {
		if t := tageIn(m[1], false); len(t) == 1 && alle(func(s zeile) bool {
			x := tageIn(s.tag, false)
			return len(x) == 1 && (x[0].tag != t[0].tag || x[0].monat != t[0].monat)
		}) {
			return lesbar(l[0].tag), m[1]
		}
	}
	if alle(func(s zeile) bool { return s.im() > 0 }) {
		genannt := monatIn.FindAllStringSubmatch(satz, -1)
		tage := tageIn(satz, false)
		direkt := false
		if m := monatDahinter.FindStringSubmatch(danach); m != nil {
			if x := monatIn.FindAllStringSubmatch(m[1], -1); x != nil {
				genannt, tage, direkt = x, nil, true
			}
		}
		if len(genannt) > 0 && (direkt || eindeutig && (!streng || len(genannt) == 1)) && alle(func(s zeile) bool {
			return !slices.ContainsFunc(genannt, func(m []string) bool { return monatsnummer(m) == s.im() || strings.Contains(s.zweck, m[0]) }) &&
				!slices.ContainsFunc(tage, func(t tag) bool { return t.monat == s.im() })
		}) {
			return strings.Split(monate, "|")[l[0].im()-1], genannt[0][0]
		}
	}
	if eindeutig && alle(func(s zeile) bool { return s.firma != "" && !kurzGenannt(satz, s.firma) }) {
		var genannt []string
		for f := range z.firmen {
			if strings.Contains(satz, f) {
				genannt = append(genannt, f)
			}
		}
		if slices.Sort(genannt); len(genannt) == 1 || !streng && len(genannt) > 0 {
			return l[0].firma, genannt[0]
		}
	}
	return "", ""
}

// kurzGenannt sagt, ob ein Wort des Namens dasteht. Oft nennt man eine Firma nur kurz.
func kurzGenannt(satz, firma string) bool {
	return slices.ContainsFunc(strings.Fields(firma), func(w string) bool { return len(w) > 3 && strings.Contains(satz, w) })
}

// anders nennt Angaben der Antwort, die in den Daten anders stehen, auf Deutsch: Mit streng liest es die Person.
func (b *belege) anders(antwort string, streng bool) []string {
	if b == nil || b.seiten == nil { // im Web gibt es keine solchen Daten
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.zeilen.pruefe(antwort, streng)
}

// pruefeNachbarn schickt eine Antwort zurück, in der neben einem Betrag der falsche Monat, Tag oder Name steht.
func (b *belege) pruefeNachbarn(antwort string) string {
	l := b.anders(antwort, false)
	if len(l) == 0 {
		return ""
	}
	return "A month, day, name, count or a word like largest or per month in it does not belong to the figure next to it. In the data it is: " + strings.Join(l, "; ") +
		". Correct that, best with o['anzahl'], o['letzte'], o['groesste'], o['monate_ohne'] or the variables of the same row, {g['betrag']}, {g['tag']}, {g['name']}. Then give the answer again, otherwise unchanged."
}
