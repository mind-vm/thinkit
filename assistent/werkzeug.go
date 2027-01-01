package assistent

import (
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/mind-vm/thinkit/agentloop"
	"github.com/mind-vm/thinkit/llm"
)

// auspacker macht aus einem Werkzeugaufruf, den das Modell als Text schreibt, das gemeinte Skript. glm-5.3-flash
// schreibt oft <tool_call>dokumente.suchen(text='x')</arg_value></tool_call>, und nach einem Hinweis meist noch einmal.
// Für JavaScript macht das agentloop.NativeToolCalls. Das Skript hat dieselben Grenzen wie jedes andere.
type auspacker struct{ llm.Client }

func (a auspacker) Complete(ctx context.Context, r llm.CompletionRequest) (llm.CompletionResponse, error) {
	x, err := a.Client.Complete(ctx, r)
	x.Content = auspacken(x.Content)
	return x, err
}

func (a auspacker) Stream(ctx context.Context, r llm.CompletionRequest, on func(string)) (llm.CompletionResponse, error) {
	x, err := a.Client.Stream(ctx, r, bisAufruf(on))
	x.Content = auspacken(x.Content)
	return x, err
}

// bisAufruf reicht Text weiter, bis ein Aufruf oder ein Skript darin beginnt. Sonst blitzte er auf, wo man die Antwort entstehen sieht.
func bisAufruf(on func(string)) func(string) {
	if on == nil {
		return nil
	}
	rest, still := "", false
	return func(s string) {
		if still {
			return
		}
		rest += s
		n := len(rest)
		for _, marke := range []string{auf, skript, hinweis, `[{'type': 'text'`, `[{"type": "text"`} {
			if i := strings.Index(rest, marke); i >= 0 {
				n, still = min(n, i), true
				continue
			}
			for k := min(len(marke)-1, len(rest)); k > 0; k-- { // vielleicht sein Anfang
				if strings.HasSuffix(rest, marke[:k]) {
					n = min(n, len(rest)-k)
					break
				}
			}
		}
		if n > 0 {
			on(rest[:n])
		}
		rest = rest[n:]
	}
}

const auf, zu, skript, hinweis = "<tool_call>", "</tool_call>", "```python\n", "<system-reminder>"

var (
	argument   = regexp.MustCompile(`(?s)<arg_key>\s*(\w+)\s*</arg_key>\s*<arg_value>(.*?)</arg_value>`)
	reste      = regexp.MustCompile(`</?(?:arg_key|arg_value|think)>`)
	nurAntwort = regexp.MustCompile(`(?m)^answer\(`)
	einAufruf  = regexp.MustCompile(`^([A-Za-z_][\w.]*)\(.*\)$`) // auf einer Zeile
)

// hinweise erfindet das Modell manchmal, als kämen sie vom System. Niemand hat sie geschickt.
var hinweise = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>`)

// ohneHinweise lässt sie weg, außer in Code: Wer danach fragt, soll ihn sehen.
func ohneHinweise(text string) string {
	if !strings.Contains(text, hinweis) {
		return text
	}
	var b strings.Builder
	ende := 0
	for _, i := range hinweise.FindAllStringIndex(ohneCode(text), -1) {
		b.WriteString(strings.TrimRight(text[ende:i[0]], " \n"))
		ende = i[1]
	}
	return strings.TrimSpace(b.String() + text[ende:])
}

// Manchmal schreibt das Modell statt des Textes die Nachricht, in der er steckt: [{'type': 'text', 'text': '…'}]. Die
// Zeichen darin sind maskiert wie in Python, aber nicht immer, deshalb liest sie kein JSON.
var (
	huelle     = regexp.MustCompile(`^\s*\[\{\s*['"]type['"]:\s*['"]text['"],\s*['"]text['"]:\s*['"]`)
	huelleEnde = regexp.MustCompile(`['"]\s*\}\s*\]?\s*$`)
	maskiert   = strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\t`, "\t", `\'`, "'", `\"`, `"`)
)

func ohneHuelle(text string) string {
	i := huelle.FindStringIndex(text)
	if i == nil {
		return text
	}
	return maskiert.Replace(huelleEnde.ReplaceAllString(text[i[1]:], ""))
}

func auspacken(text string) string {
	text = ohneHinweise(ohneHuelle(text))
	// Manchmal endet das Nachdenken erst in der Antwort, direkt vor dem Skript.
	kopf, _, _ := strings.Cut(text, "```")
	if i := strings.LastIndex(kopf, "</think>"); i >= 0 {
		text = strings.TrimSpace(text[i+len("</think>"):])
	}
	// Ein Skript beginnt auf einer eigenen Zeile, sonst gilt es als Teil der Antwort.
	if i := strings.Index(text, skript); i > 0 && text[i-1] != '\n' {
		text = text[:i] + "\n" + text[i:]
	}
	if strings.Contains(text, "```python") {
		return text
	}
	davor, rest, ok := strings.Cut(text, auf)
	if !ok {
		// Oder es fehlt nur der Rahmen. Was davor steht, ist meist dieselbe Antwort noch einmal.
		if i := nurAntwort.FindStringIndex(text); i != nil {
			return "```python\n" + strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(text[i[0]:]), "```")) + "\n```"
		}
		return text
	}
	zeilen := []string{}
	for teil := range strings.SplitSeq(rest, auf) {
		teil, _, _ = strings.Cut(teil, zu)
		if name, _, ok := strings.Cut(teil, "<arg_key>"); ok {
			args := argument.FindAllStringSubmatch(teil, -1)
			name = strings.TrimSpace(name)
			if (name == "python" || name == "code") && len(args) == 1 {
				zeilen = append(zeilen, args[0][2])
				continue
			}
			l := []string{}
			for _, x := range args {
				l = append(l, x[1]+"="+wert(x[2]))
			}
			teil = name + "(" + strings.Join(l, ", ") + ")"
		}
		code := strings.TrimSpace(reste.ReplaceAllString(teil, ""))
		if code == "" {
			continue
		}
		if !strings.Contains(code, "(") {
			return text
		}
		// Das Modell will sehen, was herauskommt.
		if m := einAufruf.FindStringSubmatch(code); m != nil && m[1] != "answer" && m[1] != "print" && !strings.HasPrefix(m[1], "emit_") {
			code = "print(" + code + ")"
		}
		zeilen = append(zeilen, code)
	}
	if len(zeilen) == 0 {
		return text
	}
	return strings.TrimSpace(strings.TrimSpace(davor) + "\n\n```python\n" + strings.Join(zeilen, "\n") + "\n```")
}

// wert ist ein Argument als Python: Zahlen, Listen und Wahrheitswerte bleiben, was sie sind, alles andere ist Text.
func wert(s string) string {
	switch t := strings.TrimSpace(s); {
	case t == "true":
		return "True"
	case t == "false":
		return "False"
	case t == "null":
		return "None"
	case json.Valid([]byte(t)):
		return t
	}
	return strconv.Quote(s)
}

// marken zeigen, dass ein Aufruf oder ein Skript als Text in der Antwort steht.
var marken = regexp.MustCompile(`</?(?:tool_call|arg_key|arg_value|function_calls|function_results|invoke|think|system-reminder)\b|<[|｜]\w*(?:tool|DSML)|\bemit_(?:table|chart|stats)\(|(?m:^answer\()|\{zahl\(`)

// pruefer schickt eine Antwort zurück, in der ein Aufruf als Text steht. Bei einer neuen Frage auch eine, für die das
// Modell nirgends nachgesehen hat, aber nur einmal: Es behauptete schon, gesucht und nichts gefunden zu haben.
func pruefer(l *lauf, neu bool) func(context.Context, agentloop.AnswerCheckInput) (string, error) {
	return func(_ context.Context, in agentloop.AnswerCheckInput) (string, error) {
		if marken.MatchString(in.Answer) {
			return "It contains a call written as text, such as <tool_call>, emit_table(...) or {zahl(...)} outside an f-string. There are no tools here and nothing of it ran. " +
				"To call a function, write exactly one ```python block that calls it and prints the result. " +
				"If you already know everything, finish with answer(\"\"\"...\"\"\") in a ```python block, without any markup or code in it.", nil
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		if neu && len(l.aufrufe) == 0 {
			neu = false
			return "You have not called any function yet, so you have looked at nothing. If the question is about the company's data, look it up now in a ```python block. " +
				"If it needs no data, give the same answer again.", nil
		}
		return "", nil
	}
}

var code = regexp.MustCompile("(?s)```.*?(?:```|$)|`[^`\\n]+`")

// ohneCode ersetzt Code durch Leerzeichen, die Stellen bleiben dieselben. Wer nach Code fragt, soll ihn bekommen.
func ohneCode(text string) string {
	return code.ReplaceAllStringFunc(text, func(s string) string { return strings.Repeat(" ", len(s)) })
}

// vorMarken ist, was von der Antwort bleibt, wenn auch die Hinweise nicht geholfen haben.
func vorMarken(text string) string {
	if i := marken.FindStringIndex(text); i != nil {
		text = text[:i[0]]
	}
	return strings.TrimSpace(text)
}
