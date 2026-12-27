package agentloop

import (
	"regexp"
	"strings"
)

// responseStreamer routes LLM streaming chunks to the run's event callback
// as long as they are prose, and goes silent for the rest of the reply once a
// script begins.
//
// A script can begin anywhere: models like to say what they are about to do
// before they write it. So every line that opens a fenced block is held back
// until it is complete and then judged by the extractor the loop itself uses.
// Deciding once, from the start of the reply, put the script on the screen as
// part of the answer.
//
// The remark before a script has been emitted by then. A consumer drops it
// when "execute_js" follows; only the loop knows that it was not the answer.
//
// The first chunks are held back (32 chars or until a newline, whichever
// comes first) so a partial "DONE" marker isn't ambiguous.
type responseStreamer struct {
	onEvent func(RunEvent)
	// isScript reports whether a reply carries a script.
	isScript func(reply string) bool
	held     string // received, not yet emitted
	mode     string // "" until decided, then "prose" | "script"
}

// newResponseStreamer constructs a streamer that forwards prose to onEvent as
// RunEvents of type "response_chunk". onEvent may be nil, which makes the
// streamer a no-op.
func newResponseStreamer(onEvent func(RunEvent)) *responseStreamer {
	return &responseStreamer{onEvent: onEvent, isScript: func(r string) bool { return ExtractJSBlock(r) != "" }}
}

// fenceRe finds what may open a fenced block. At the end of the text a shorter
// run counts too: the rest of it can be in the next chunk.
var fenceRe = regexp.MustCompile("`{3,}|~{3,}|`+$|~+$")

func (s *responseStreamer) onChunk(chunk string) {
	if s.onEvent == nil || s.mode == "script" {
		return
	}
	s.held += chunk
	if s.mode == "" {
		s.held = strings.TrimLeft(s.held, " \t\r\n")
		if len(s.held) < 32 && !strings.Contains(s.held, "\n") {
			return
		}
		s.mode = "prose"
		if first, rest, ok := strings.Cut(s.held, "\n"); ok && strings.TrimRight(first, "\r") == "DONE" {
			s.held = rest
		}
	}
	ready := 0 // how much of held is known to be prose
	for ready < len(s.held) {
		line, complete := s.held[ready:], false
		if i := strings.IndexByte(line, '\n'); i >= 0 {
			line, complete = line[:i+1], true
		}
		fence := fenceRe.FindString(line)
		if fence == "" {
			ready += len(line)
			continue
		}
		if !complete {
			// Only a run at the very start of the line or a whole fence can
			// matter, but holding the rest of one line costs nothing visible.
			ready += fenceRe.FindStringIndex(line)[0]
			break
		}
		// The body and the closing fence are stand-ins, so that the extractor
		// can judge the opening line before the script has arrived.
		if s.isScript(line + "0\n" + fence) {
			s.emit(s.held[:ready])
			s.mode, s.held = "script", ""
			return
		}
		ready += len(line)
	}
	s.emit(s.held[:ready])
	s.held = s.held[ready:]
}

// close emits what was held back for a fence that never came. The reply is
// complete, so an answer ending in one would otherwise lose its last line.
func (s *responseStreamer) close() {
	if s.mode == "prose" {
		s.emit(s.held)
		s.held = ""
	}
}

func (s *responseStreamer) emit(text string) {
	if text != "" && s.onEvent != nil {
		s.onEvent(RunEvent{Type: "response_chunk", Content: text})
	}
}
