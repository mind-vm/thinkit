package assistent

import (
	"regexp"
	"strings"

	"github.com/mind-vm/thinkit/llm"
)

// Bei Beantworten darf eine Antwort Code enthalten, wenn jemand danach fragt. Manchmal steht dort aber der Befehl für ein
// Diagramm oder dessen Daten, und niemand zeichnet es: Die Person sieht nur den Text.

var (
	// rohcode sind Blöcke, die für Programme gedacht sind. Ein Block ohne Sprache kann ein Entwurf für einen Brief sein.
	rohcode = regexp.MustCompile("(?s)[ \\t]*```(?:python|chart|stats|table|json|js|javascript)[^\\n`]*\\n(.*?)(?:```|$)")
	// alsMarke ist dasselbe als <stats>[…]</stats>.
	alsMarke  = regexp.MustCompile(`(?is)<(?:stats|chart|emit_\w+)\b[^>\n]*>.*?(?:</(?:stats|chart|emit_\w+)>|$)`)
	willCode  = regexp.MustCompile("(?i)```|\\b(?:code|quellcode|quelltext|python|java|javascript|typescript|sql|html|css|json|xml|yaml|csv|skripte?|scripts?|programm\\w*|funktion\\w*|formeln?|regex|makros?|befehle?|shell|bash|api)\\b")
	kommentar = regexp.MustCompile(`^(?:\s*(?:#|//)[^\n]*\n?|\s*)*$`)
	leerraum  = regexp.MustCompile(`\n{3,}`)
)

func fragtNachCode(verlauf []llm.Message) bool {
	for _, m := range verlauf {
		if m.Role == "user" && willCode.MatchString(m.Content) {
			return true
		}
	}
	return false
}

// hatRohcode sagt, ob ein Block mehr enthält als Kommentare. Die fallen ohne Rückfrage weg, siehe ohneRohcode.
func hatRohcode(antwort string) bool {
	if alsMarke.MatchString(ohneCode(antwort)) {
		return true
	}
	for _, m := range rohcode.FindAllStringSubmatch(antwort, -1) {
		if !kommentar.MatchString(m[1]) {
			return true
		}
	}
	return false
}

func ohneRohcode(antwort string) string {
	if alsMarke.MatchString(ohneCode(antwort)) {
		antwort = strings.TrimSpace(leerraum.ReplaceAllString(alsMarke.ReplaceAllString(antwort, ""), "\n\n"))
	}
	if !rohcode.MatchString(antwort) {
		return antwort
	}
	return strings.TrimSpace(leerraum.ReplaceAllString(rohcode.ReplaceAllString(antwort, ""), "\n\n"))
}

const hinweisRohcode = "It contains a code block, but the person did not ask for code and sees it as plain text: nothing in it is drawn. " +
	"If you have already emitted this chart, table or figures in a script, they are shown: just leave the block out. If not, and it helps, emit it now in a ```python block. Then give the same answer without the block."
