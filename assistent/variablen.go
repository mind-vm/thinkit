package assistent

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/mind-vm/thinkit/python/adapters/thinkit"
	"github.com/mind-vm/thinkit/sandbox"
)

// Beim Abschreiben aus einer Ausgabe nimmt ein Modell manchmal den falschen Wert: die erste Zahlung als die größte. Deshalb
// nennt es in der Antwort die Variable, {zahl(o['groesste']['betrag'], 2, '€')}, und eingesetzt wird hier.

// variablen ist die Sprache eines Laufs. Sie merkt sich, was die Skripte hinterlassen haben.
type variablen struct {
	*thinkit.Language
	sb      *sandbox.Sandbox
	zustand json.RawMessage
	namen   map[string]bool
	werte   map[string]string // schon ausgewertet, auch für die Zeit nach dem Lauf
	fehler  map[string]string
	zu      bool // der Lauf ist vorbei, sb gibt es nicht mehr
}

func (v *variablen) Run(ctx context.Context, sb *sandbox.Sandbox, script string, state json.RawMessage, maxState int) (string, json.RawMessage, error) {
	logs, next, err := v.Language.Run(ctx, sb, script, state, maxState)
	if next != nil {
		v.sb, v.zustand, v.namen, v.werte, v.fehler = sb, next, map[string]bool{}, map[string]string{}, map[string]string{}
		for zeile := range strings.SplitSeq(v.Shape(next), "\n") {
			if name, _, ok := strings.Cut(zeile, ":"); ok {
				v.namen[name] = true
			}
		}
	}
	return logs, next, err
}

var (
	bezeichner = regexp.MustCompile(`^[\s(+-]*([A-Za-z_]\w*)`)
	formatiert = regexp.MustCompile(`:[ ,_.\d]*[fdg%]?$`)              // {x:,.2f}
	verbunden  = regexp.MustCompile(`^\s*(?:'[^']*'|"[^"]*")\.join\(`) // {', '.join(ohne)}
	nachkomma  = regexp.MustCompile(`:[ ,_\d]*\.(\d)f$`)
	// Blöcke erscheinen von selbst. {chart} im Text meint einen, ist aber keine Variable.
	// {n} ist eine vergessene Variable, {Name} eher eine Lücke in einer Vorlage.
	kleinName  = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	satzImText = regexp.MustCompile(`\pL \{'\w+': `) // ein ganzer Datensatz aus einem f-String, mitten im Satz
	nurMonat   = regexp.MustCompile(`monat'?"?\]\[(?:5:7?|-2:)\]\s*$`)
	blockname  = regexp.MustCompile(`(?i)^\s*(?:emit_)?(?:charts?|tables?|stats|blocks?|diagramm|tabelle|kennzahlen)(?:_?\w+)?\s*(?::.*)?$`)
	isoTag     = regexp.MustCompile(`(^|[\s(*„"])(\d{4})-(\d{2})-(\d{2})($|[\s),;:*“"]|\.(?:\D|$))`)
	isoMonat   = regexp.MustCompile(`^(\d{4})-(0[1-9]|1[0-2])$`)
	isoMonatIn = regexp.MustCompile(`(?:^|[\s(*„\[/])(20\d{2})-(0[1-9]|1[0-2])(?:$|[\s),;:*“"!?\]/]|\.(?:\D|$))`)
	// RE 2026-10 ist eine Nummer und kein Monat.
	nummerDavor = regexp.MustCompile(`(?:(?i:\b(?:RE|Nr|Nummer|Rechnung|Vertrag|Beleg|Auftrag|Angebot|Zweck)\b[.:]?)|[A-Z]{2,}|\d)\s*$`)
	rechnetMit  = regexp.MustCompile(`[\[(]`)
	// halbAuf ist der Anfang eines Ausdrucks mit Zugriff oder Aufruf: {t['zweck
	halbAuf = regexp.MustCompile(`^\{[\s(]*[A-Za-z_]\w*(?:\.\w+)*[\[(]`)
)

// gemeint sagt, ob in den Klammern ein Ausdruck steht und nicht etwa eine Vorlage mit {name}.
func (v *variablen) gemeint(ausdruck string) bool {
	if v.sb != nil && verbunden.MatchString(ausdruck) {
		return true
	}
	m := bezeichner.FindStringSubmatch(ausdruck)
	return m != nil && v.sb != nil && (v.namen[m[1]] || rechnetMit.MatchString(ausdruck))
}

// imBlock sagt dasselbe für einen Block. In JSON und CSV ist ein Name allein oder ein Aufruf immer gemeint, auch ein unbekannter. Ohne Art
// kann es Programmtext sein, deshalb muss der Name dort bekannt sein.
func (v *variablen) imBlock(ausdruck, art string) bool {
	m := bezeichner.FindStringSubmatch(ausdruck)
	daten := art == "json" || art == "csv"
	if daten && v.sb != nil && strings.HasPrefix(strings.TrimSpace(ausdruck), "[") && strings.Contains(ausdruck, " for ") {
		return true // [... for m in monate]
	}
	return m != nil && v.sb != nil && (daten && (strings.TrimSpace(ausdruck) == m[1] || strings.Contains(ausdruck, "(")) || v.namen[m[1]] || helfer[m[1]] && strings.Contains(ausdruck, "("))
}

var helfer = map[string]bool{"zahl": true, "round": true, "json": true, "str": true, "int": true, "float": true, "len": true, "sum": true, "max": true, "min": true, "abs": true, "sorted": true}

// wert wertet einen Ausdruck für den Text aus. Die Variablen bleiben, wie sie sind.
func (v *variablen) wert(ctx context.Context, ausdruck string) (string, error) {
	return v.auswerten(ctx, ausdruck, "import json\nprint(json.dumps("+formatiert.ReplaceAllString(ausdruck, "")+"))", func(aus string) (string, error) {
		w, err := gelesen(aus)
		if m := isoMonat.FindStringSubmatch(w); m != nil && strings.Contains(ausdruck, "monat") {
			w = monatsname(m[2]) + " " + m[1] // eine Nummer wie 2026-10 heißt anders
		}
		if n, e := strconv.Atoi(w); e == nil && n >= 1 && n <= 12 && nurMonat.MatchString(ausdruck) {
			w = monatsname(w)
		}
		return w, err
	})
}

// daten wertet einen Ausdruck für einen Block mit JSON oder CSV aus. Ein Programm liest ihn, also 1234.5 und nicht 1.234,50.
// trenner macht aus einer Liste Zeilen, leer: JSON. kopf ist die Kopfzeile, die schon dasteht.
func (v *variablen) daten(ctx context.Context, ausdruck, trenner, kopf string) (string, error) {
	innen := formatiert.ReplaceAllString(ausdruck, "")
	if m := nachkomma.FindStringSubmatch(ausdruck); m != nil {
		innen = "round(" + innen + ", " + m[1] + ")"
	}
	if trenner != "" {
		innen = "zeilen(" + innen + ", " + strconv.Quote(trenner) + ", " + strconv.Quote(kopf) + ")"
	}
	return v.auswerten(ctx, "```"+innen, datenSkript+"print(json.dumps("+innen+", ensure_ascii=False, indent=2))", func(aus string) (string, error) { return aus, nil })
}

const datenSkript = `import json
def zahl(wert, stellen=2, einheit=''):
    return round(float(wert), stellen)
def spalten(kopf, namen):
    # Zu jeder Spalte der Kopfzeile das Feld. Die Reihenfolge im Datensatz ist eine andere, oft die nach dem Alphabet.
    gleich = [{'summe', 'betrag', 'ausgaben', 'kosten', 'gesamt', 'umsatz'}, {'anzahl', 'zahlungen', 'buchungen'}, {'name', 'empfänger', 'empfaenger', 'lieferant', 'partner'}, {'tag', 'datum'}]
    def worte(s):
        return set(''.join([c if c.isalnum() else ' ' for c in s.lower()]).split())
    def art(s):
        w = worte(s)
        if 'anzahl' in w:
            return 1
        for i, g in enumerate(gleich):
            if w & g:
                return i
        return -1
    aus = {}
    for passt in (lambda k, n: worte(k) == worte(n), lambda k, n: worte(k) & worte(n), lambda k, n: art(k) >= 0 and art(k) == art(n)):
        offen = [k for k in kopf if k not in aus]
        frei = [n for n in namen if n not in aus.values()]
        for k in offen:
            l = [n for n in frei if passt(k, n)]
            if len(l) == 1 and len([o for o in offen if passt(o, l[0])]) == 1:
                aus[k] = l[0]
    offen = [k for k in kopf if k not in aus]
    frei = [n for n in namen if n not in aus.values()]
    if len(offen) == 1 and len(frei) == 1:
        aus[offen[0]] = frei[0]
    elif offen:
        raise ValueError('the columns ' + ', '.join(offen) + ' of your header are not clear, the rows have ' + ', '.join(namen) + '. Use these names in the header, or leave the header out')
    return [aus[k] for k in kopf]
def zeilen(x, trenner, kopf):
    if isinstance(x, dict):
        x = [[k, w] for k, w in x.items()]
    if not isinstance(x, (list, tuple)):
        return x
    def feld(w):
        w = '' if w is None else str(w)
        return '"' + w.replace('"', '""') + '"' if trenner in w or '"' in w or '\n' in w else w
    kopf = [k.strip().strip('"') for k in kopf.split(trenner)] if kopf else []
    aus = []
    for z in x:
        if isinstance(z, dict):
            if not kopf:
                kopf = list(z)
                aus.append(trenner.join([feld(k) for k in kopf]))
            z = [z[n] for n in spalten(kopf, list(z))]
        elif kopf and isinstance(z, (list, tuple)) and len(z) != len(kopf):
            raise ValueError('your header has ' + str(len(kopf)) + ' columns, the rows have ' + str(len(z)))
        aus.append(trenner.join([feld(w) for w in z]) if isinstance(z, (list, tuple)) else str(z))
    return '\n'.join(aus)
`

func (v *variablen) auswerten(ctx context.Context, schluessel, skript string, lies func(string) (string, error)) (string, error) {
	if w, ok := v.werte[schluessel]; ok {
		return w, nil
	}
	if f, ok := v.fehler[schluessel]; ok {
		return "", errors.New(f)
	}
	if v.zu {
		return "", errors.New("the task is over")
	}
	ctx, ende := context.WithTimeout(ctx, 2*time.Second)
	defer ende()
	aus, _, err := v.Language.Run(ctx, v.sb, skript, v.zustand, 0)
	w := ""
	if err == nil {
		w, err = lies(strings.TrimSpace(aus))
	}
	if err != nil {
		zeile, _, _ := strings.Cut(err.Error(), "\n")
		v.fehler[schluessel] = zeile
		return "", errors.New(zeile)
	}
	v.werte[schluessel] = w
	return w, nil
}

// lesbar schreibt 2026-11-30 als 30.11.2026. In Verweisen, Kennungen und Code bleibt es stehen.
func lesbar(text string) string {
	i := isoTag.FindAllStringSubmatchIndex(ohneCode(text), -1)
	for _, m := range slices.Backward(i) {
		text = text[:m[4]] + text[m[8]:m[9]] + "." + text[m[6]:m[7]] + "." + text[m[4]:m[5]] + text[m[9]:]
	}
	i = isoMonatIn.FindAllStringSubmatchIndex(ohneCode(text), -1)
	for _, m := range slices.Backward(i) {
		if nummerDavor.MatchString(text[max(0, m[2]-20):m[2]]) {
			continue
		}
		text = text[:m[2]] + monatsname(text[m[4]:m[5]]) + " " + text[m[2]:m[3]] + text[m[5]:]
	}
	return text
}

func monatsname(nummer string) string {
	n, _ := strconv.Atoi(nummer)
	return strings.Split(monate, "|")[n-1]
}

// gelesen schreibt einen Wert so, wie man ihn hier liest, auch ohne zahl().
func gelesen(s string) (string, error) {
	d := json.NewDecoder(strings.NewReader(s))
	d.UseNumber()
	var x any
	if err := d.Decode(&x); err != nil {
		return "", err
	}
	switch x := x.(type) {
	case string:
		return lesbar(strings.Join(strings.Fields(x), " ")), nil
	case json.Number:
		if n, err := x.Int64(); err == nil {
			if n >= 1900 && n <= 2100 { // wohl ein Jahr
				return x.String(), nil
			}
			return alsZahl(float64(n), 0, ""), nil
		}
		f, err := strconv.ParseFloat(x.String(), 64)
		return alsZahl(f, 2, ""), err
	}
	return "", errors.New("this is neither a figure nor text")
}

// einsatz setzt Werte in Text ein, der Stück für Stück kommt.
type einsatz struct {
	v      *variablen
	ctx    context.Context
	rest   string          // noch nicht entschieden
	block  bool            // in ```
	art    string          // was hinter ``` steht: json
	kurz   bool            // in `
	nackt  strings.Builder // der Text ohne das Eingesetzte: was das Modell selbst getippt hat
	werte  []string
	aus    []string // die Ausdrücke dazu
	fremd  []string // {n}, ohne dass es n gibt
	kaputt bool     // ein Block mit JSON ist keines
	bild   bool     // {chart} stand da
	offen  []string // was sich nicht auswerten ließ, mit dem Grund
	statt  string   // steht dafür in der Antwort, leer: der Ausdruck bleibt
}

const (
	maxAusdruck = 400
	fehltHier   = "(fehlt)" // steht für einen Wert, den es auch nach den Hinweisen nicht gab
)

// eingesetzt merkt sich Werte, die aus Variablen kamen. Sie sind belegt, auch wenn kein Skript sie ausgegeben hat.
func (b *belege) eingesetzt(werte []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.gedruckt.WriteString(strings.Join(werte, "\n") + "\n")
}

// worte sammelt den Text in einem Ergebnis, etwa aus einem Dokument.
func worte(x any, b *strings.Builder) {
	switch x := x.(type) {
	case string:
		b.WriteString(x + "\n")
	case []any:
		for _, y := range x {
			worte(y, b)
		}
	case map[string]any:
		for _, y := range x {
			worte(y, b)
		}
	}
}

// klammer sucht das Ende eines Ausdrucks, der mit { beginnt. 0: Es kommt noch, -1: Es ist keiner.
func klammer(s string) int { return paar(s, '{', '}') }

// eckig beginnt ein Ausdruck in der falschen Klammer: [zahl(o['summe'], 2, '€')]. In einem Text steht das sonst nie.
const eckig = "[zahl("

func paar(s string, auf, zu byte) int {
	tief, quote := 0, byte(0)
	for i := range len(s) {
		c := s[i]
		switch {
		case c == '\n' || i > maxAusdruck:
			return -1
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == auf:
			tief++
		case c == zu:
			if tief--; tief == 0 {
				return i + 1
			}
		}
	}
	return 0
}

// halb sagt, wie weit ein Ausdruck reicht, dem eine Klammer oder ein Anführungszeichen fehlt, wie {t['zweck}. 0: Es ist keiner.
func halb(s string) int {
	i := len(halbAuf.FindString(s))
	if i == 0 {
		return 0
	}
	tief := strings.Count(s[1:i], "(") + strings.Count(s[1:i], "[")
	for j, c := range s[i:] {
		switch {
		case c == '}':
			return i + j + 1
		case j > 80 || strings.ContainsRune("\n“”„{", c):
			return i + j
		case c == '(' || c == '[':
			tief++
		case c == ')' || c == ']':
			tief--
		case tief <= 0 && c != '.' && c != '_' && !unicode.IsLetter(c):
			return i + j
		}
	}
	return len(s)
}

// dazu nimmt mehr Text an und gibt zurück, was davon feststeht. ende: Es kommt nichts mehr.
func (e *einsatz) dazu(s string, ende bool) string {
	e.rest += s
	var out strings.Builder
	roh := func(n int) {
		out.WriteString(e.rest[:n])
		e.nackt.WriteString(e.rest[:n])
		e.rest = e.rest[n:]
	}
	for e.rest != "" {
		i := strings.IndexAny(e.rest, "{[`\n")
		if i < 0 {
			roh(len(e.rest))
			break
		}
		roh(i)
		switch e.rest[0] {
		case '\n':
			e.kurz = false
			roh(1)
		case '[':
			if !ende && len(e.rest) < len(eckig) && strings.HasPrefix(eckig, e.rest) && !e.kurz && !e.block {
				return out.String()
			}
			n := 0
			if strings.HasPrefix(e.rest, eckig) && !e.kurz && !e.block && e.v.sb != nil {
				if n = paar(e.rest, '[', ']'); !ende && (n == 0 || n == len(e.rest)) {
					return out.String() // auch das Zeichen danach zählt
				}
			}
			if n <= 0 {
				roh(1)
				continue
			}
			// Mit ( dahinter ist es der Text eines Verweises, dann bleiben die Klammern.
			innen := "{" + e.rest[1:n-1] + "}"
			if n < len(e.rest) && e.rest[n] == '(' {
				roh(1)
				e.rest = innen + e.rest[n-2:]
			} else {
				e.rest = innen + e.rest[n:]
			}
		case '`':
			if !ende && len(e.rest) < 3 && strings.Trim(e.rest, "`") == "" {
				return out.String() // vielleicht ```
			}
			if strings.HasPrefix(e.rest, "```") {
				if n := strings.IndexByte(e.rest, '\n'); e.block {
					e.block = false
				} else if n < 0 && !ende {
					return out.String() // die Art kommt noch
				} else {
					e.block, e.art = true, "?"
					if art := strings.ToLower(strings.TrimSpace(e.rest[3:max(3, n)])); n > 0 && !strings.Contains(art, "`") {
						e.art = art
					}
				}
				e.kurz = false
				roh(3)
				continue
			}
			e.kurz = !e.kurz && !e.block
			roh(1)
		default:
			if e.kurz || e.block && !slices.Contains(datenArten, e.art) {
				roh(1)
				continue
			}
			n := klammer(e.rest)
			if n == 0 && !ende {
				return out.String()
			}
			if e.block {
				w, ok := "", false
				if n > 0 && e.v.imBlock(e.rest[1:n-1], e.art) {
					w, ok = e.imBlock(e.rest[:n])
				}
				if !ok {
					roh(1)
					continue
				}
				out.WriteString(w)
				e.nackt.WriteString(" ")
				e.rest = e.rest[n:]
				continue
			}
			if n > 0 && blockname.MatchString(e.rest[1:n-1]) && !e.v.namen[strings.TrimSpace(e.rest[1:n-1])] {
				e.bild = true
				if e.statt == "" {
					out.WriteString(e.rest[:n])
				}
				e.rest = e.rest[n:]
				continue
			}
			if h := halb(e.rest); n <= 0 && h > 0 && e.v.sb != nil {
				e.offen = append(e.offen, e.rest[:h]+" (a bracket, a quote or the closing brace is missing)")
				if w := e.statt; w == "" {
					out.WriteString(e.rest[:h])
				} else {
					out.WriteString(w)
				}
				e.nackt.WriteString(" ")
				e.rest = e.rest[h:]
				continue
			}
			if n <= 0 || !e.v.gemeint(e.rest[1:n-1]) {
				if n > 0 && e.v.sb != nil && kleinName.MatchString(e.rest[1:n-1]) {
					e.fremd = append(e.fremd, e.rest[:n])
				}
				roh(1)
				continue
			}
			w, err := e.v.wert(e.ctx, e.rest[1:n-1])
			if err != nil {
				e.offen = append(e.offen, e.rest[:n]+" ("+err.Error()+")")
				if w = e.statt; w == "" {
					w = e.rest[:n]
				}
			} else {
				e.werte, e.aus = append(e.werte, w), append(e.aus, e.rest[1:n-1])
			}
			out.WriteString(w)
			e.nackt.WriteString(" ")
			e.rest = e.rest[n:]
		}
	}
	return out.String()
}

// datenArten sind Blöcke, in die Werte gehören. In einem Beispiel für Python oder JavaScript bleiben Klammern stehen.
var datenArten = []string{"json", "csv", "", "text"}

// imBlock setzt einen Wert in einen Block mit Daten ein. false: Die Klammern bleiben stehen.
func (e *einsatz) imBlock(klammern string) (string, bool) {
	trenner, kopf := "", ""
	if e.art == "csv" {
		_, davor, _ := strings.Cut(e.nackt.String()[strings.LastIndex(e.nackt.String(), "```"):], "\n")
		kopf, _, _ = strings.Cut(strings.TrimLeft(davor, "\n"), "\n")
		if trenner = ","; strings.Contains(kopf, ";") {
			trenner = ";"
		}
		if kopf = strings.TrimSpace(kopf); !strings.HasSuffix(davor, "\n") { // mitten in einer Zeile
			kopf = ""
		}
	}
	w, err := e.v.daten(e.ctx, klammern[1:len(klammern)-1], trenner, kopf)
	if err != nil {
		if e.art != "json" && e.art != "csv" { // dort kann auch Programmtext stehen
			return "", false
		}
		e.offen = append(e.offen, klammern+" ("+err.Error()+")")
		switch {
		case e.statt == "":
			return "", false
		case e.art == "json":
			return "null", true
		}
		return e.statt, true
	}
	e.werte = append(e.werte, w)
	var text string
	if json.Unmarshal([]byte(w), &text) != nil || w == "null" {
		return w, true
	}
	if e.art == "csv" {
		return text, true
	}
	if json.Valid([]byte(text)) && strings.ContainsAny(text[:1], "[{") { // json.dumps(...)
		return text, true
	}
	zeile := e.nackt.String()
	if strings.Count(zeile[strings.LastIndexByte(zeile, '\n')+1:], `"`)%2 == 1 { // steht schon in Anführungszeichen
		return strings.Trim(w, `"`), true
	}
	if e.art == "json" {
		return w, true
	}
	return text, true
}

// hinweisLeer: Nur Blöcke sind keine Antwort.
const hinweisLeer = "It is empty. Blocks do not replace it: answer the question in one or two sentences, with the figure that matters. The blocks you emitted are already there, do not emit them again."

var jsonBlock = regexp.MustCompile("(?s)```json[ \\t]*\n(.*?)```")

// einsetzen macht aus dem, was das Modell geschrieben hat, die Antwort.
func (v *variablen) einsetzen(ctx context.Context, text, statt string) (string, *einsatz) {
	e := &einsatz{v: v, ctx: ctx, statt: statt}
	text = e.dazu(text, true)
	if v.sb != nil {
		for _, m := range jsonBlock.FindAllStringSubmatch(text, -1) {
			e.kaputt = e.kaputt || !json.Valid([]byte(m[1]))
		}
	}
	if satzImText.MatchString(ohneCode(text)) {
		e.offen = append(e.offen, "a whole row instead of one of its fields, like {o['hoechster_monat']} instead of {o['hoechster_monat']['monat']}")
	}
	return text, e
}

func (e *einsatz) hinweis() string {
	if len(e.offen) == 0 {
		if len(e.fremd) > 0 {
			return "There is no variable for " + strings.Join(e.fremd, ", ") + ", so the person reads it as it stands. Set it in a script first or write what belongs there. Then give the answer again, otherwise unchanged."
		}
		if e.bild {
			return "The person would read a name like {chart} as it stands. Blocks appear on their own below the answer. Give the answer again without it: its first sentence answers the question in words."
		}
		if e.kaputt {
			return "The json block in it is not valid JSON. Put the whole result into a variable in a script, daten = [...], and write only {daten} into the block: it becomes the JSON. No loops there. Give the answer again, otherwise unchanged."
		}
		return ""
	}
	return "These expressions in it could not be filled in: " + strings.Join(e.offen, ", ") + ". Only variables of your scripts can stand there, and what they hold must be one figure or text. " +
		"Correct them, or set the variable in a script first. Then give the answer again, otherwise unchanged."
}

// tippbar findet in einem Skript Zahlen, die aussehen wie ein Betrag: mit Cent oder mit fünf Stellen.
var tippbar = regexp.MustCompile(`(?:^|[^\w.,-])-?(\d+\.\d{1,2}|\d{5,}|\d{1,3}(?:\.\d{3})+(?:,\d{2})?|\d+,\d{2})(?:$|[^\w.]|\.\D)`)

var (
	zuweisung = regexp.MustCompile(`^([A-Za-z_]\w*)\s*[+]?=[^=]`)
	wort      = regexp.MustCompile(`[A-Za-z_]\w*`)
)

// benutzt ist das letzte Skript und aus früheren nur, woher seine Variablen ihren Wert haben. Was das Modell davor einmal
// getippt und dann verbessert hat, zählt nicht mehr.
func benutzt(skripte []string) string {
	if len(skripte) == 0 {
		return ""
	}
	letztes := skripte[len(skripte)-1]
	woher := map[string]string{}
	merke := func(skript string, in map[string]string) {
		name := ""
		for zeile := range strings.SplitSeq(skript, "\n") {
			if zeile == "" || strings.ContainsRune(" \t)]}#", rune(zeile[0])) { // geht weiter
				if name != "" {
					in[name] += zeile + "\n"
				}
				continue
			}
			name = ""
			if m := zuweisung.FindStringSubmatch(zeile); m != nil {
				name = m[1]
				in[name] = zeile + "\n"
			}
		}
	}
	for _, s := range skripte[:len(skripte)-1] {
		merke(s, woher)
	}
	hier := map[string]string{}
	merke(letztes, hier)
	for name := range hier {
		delete(woher, name)
	}
	out := letztes
	for offen := letztes; offen != ""; {
		neu := ""
		for _, name := range wort.FindAllString(offen, -1) {
			neu += woher[name]
			delete(woher, name)
		}
		out += "\n" + neu
		offen = neu
	}
	return out
}

var (
	schleife     = regexp.MustCompile(`^for\s+([\w\s,()]+?)\s+in\b`)
	eigene       = regexp.MustCompile(`\bfor\s+([\w\s,()]+?)\s+in\b`)
	antwortBauen = regexp.MustCompile(`(?m)^answer\(`)
)

// uebrig nennt Variablen einer Schleife, die in der Antwort stehen. Darin ist nur der letzte Durchlauf: Wer die fünf neuesten
// Mieten ausgibt und dann {u['tag']} schreibt, nennt die fünfte.
func (b *belege) uebrig(ausdruecke []string) (out []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	namen := map[string]bool{}
	for _, s := range b.skripte {
		for zeile := range strings.SplitSeq(s, "\n") {
			if m := schleife.FindStringSubmatch(zeile); m != nil {
				for _, n := range wort.FindAllString(m[1], -1) {
					namen[n] = true
				}
			} else if m := zuweisung.FindStringSubmatch(zeile); m != nil {
				delete(namen, m[1])
			}
		}
	}
	if b.gebaut {
		if ausdruecke = nil; len(b.skripte) > 0 {
			letztes := b.skripte[len(b.skripte)-1]
			if i := antwortBauen.FindAllStringIndex(letztes, -1); i != nil {
				rest := letztes[i[len(i)-1][0]:]
				for _, m := range eigene.FindAllStringSubmatch(rest, -1) { // join(f"{r['name']}" for r in rows)
					for _, n := range wort.FindAllString(m[1], -1) {
						delete(namen, n)
					}
				}
				for rest != "" {
					j := strings.IndexByte(rest, '{')
					if j < 0 {
						break
					}
					n := klammer(rest[j:])
					if n <= 0 {
						rest = rest[j+1:]
						continue
					}
					ausdruecke = append(ausdruecke, rest[j+1:j+n-1])
					rest = rest[j+n:]
				}
			}
		}
	}
	for _, a := range ausdruecke {
		if strings.Contains(a, " for ") {
			continue // hat eine eigene Schleife
		}
		if m := ersterName.FindStringSubmatch(a); m != nil && namen[m[1]] && !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	return out
}

// ersterName ist die Variable, um die es geht, auch in zahl(u['betrag'], 2).
var ersterName = regexp.MustCompile(`^[\s(+-]*(?:(?:zahl|round|abs|str|float|int)\()*[\s(+-]*([A-Za-z_]\w*)`)

// gerechnet findet einen getippten Betrag in einer Rechnung, 76732.83 / 11. Ein Faktor wie 1.19 ist keiner.
var gerechnet = regexp.MustCompile(`(?:^|[^\w.])(\d{3,}\.\d{1,2})\s*[-+*/]|[-+*/]\s*(\d{3,}\.\d{1,2})(?:$|[^\w.])`)

// abgetippte nennt Beträge der Antwort, die das Modell selbst geschrieben hat, statt ihre Variable zu nennen. nackt ist der
// Text ohne das Eingesetzte, ausdruecke ist, was dort stand. Was in einem Dokument oder in der Frage steht, hat keine Variable.
func (b *belege) abgetippte(antwort, nackt string, ausdruecke []string) (out []string) {
	if b == nil || !b.betraege || b.unvollstaendig {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	erlaubt := zahlenIn(b.gefragt, b.wortlaut.String())
	tageErlaubt, schon := b.bekannteTage(), map[string]bool{}
	nenneTage := func(l []tag) {
		for _, x := range l {
			if s := x.String(); !x.grenze() && !tageErlaubt.hat(x) && !schon[s] {
				schon[s] = true
				out = append(out, s)
			}
		}
	}
	nenne := func(betrag string) {
		if !erlaubt[cent(strings.TrimSuffix(betrag, " €"))[0]] && !schon[betrag] {
			schon[betrag] = true
			out = append(out, betrag)
		}
	}
	skripte := b.skripte
	if !b.gebaut {
		for _, m := range inAntwort.FindAllStringSubmatch(nackt, -1) {
			nenne(m[1] + " €")
		}
		nenneTage(tageIn(nackt, true))
		skripte = append(slices.Clone(skripte), strings.Join(ausdruecke, "\n"))
	}
	code := benutzt(skripte)
	imCode := tage{}
	imCode.dazu(tageIn(code, false)...)
	nenneTage(slices.DeleteFunc(tageIn(antwort, true), func(x tag) bool { return !imCode.hat(x) }))
	for _, m := range gerechnet.FindAllStringSubmatch(code, -1) {
		nenne(m[1] + m[2])
	}
	var getippt []int64
	for _, m := range tippbar.FindAllStringSubmatch(code, -1) {
		getippt = append(getippt, cent(m[1])...)
	}
	for _, m := range inAntwort.FindAllStringSubmatch(antwort, -1) {
		c, spanne := cent(m[1])[0], int64(0)
		if !strings.Contains(m[1], ",") {
			spanne = 99
		}
		if slices.ContainsFunc(getippt, func(x int64) bool { return max(x-c, c-x) <= spanne }) {
			nenne(m[1] + " €")
		}
	}
	return out
}

func (b *belege) pruefeGetippt(antwort, nackt string, ausdruecke []string) string {
	if l := b.uebrig(ausdruecke); len(l) > 0 {
		return "It uses " + strings.Join(l, ", ") + ", left over from a for loop: that is only the last row the loop went through, not the newest and not each of them. " +
			"Take the row you mean from the list, letzte = rows[0] for the newest, or a function's o['letzte'], under its own name. For several rows build the text in a script, tage = ', '.join(r['tag'] for r in rows). Then give the answer again."
	}
	l := b.abgetippte(antwort, nackt, ausdruecke)
	if len(l) == 0 {
		return ""
	}
	wie := "write the variable in braces where the figure belongs, like {zahl(o['summe'], 2, '€')}: it is filled in for the person"
	if b.gebaut {
		wie = "use the variable in the f-string, like answer(f\"... {zahl(o['summe'], 2, '€')} ...\"), and never a figure or day you typed, not even through a variable you set to it"
	}
	return "You typed these amounts or days yourself, in the answer or in a script it rests on: " + strings.Join(l, ", ") + ". Copying mixes figures up. Give the same answer again, but " + wie +
		". Take care that each variable is the one the sentence names. If no variable holds a figure, compute it into one in a script first, from variables: schnitt = o['summe'] / 11, never 1234.56 / 11."
}
