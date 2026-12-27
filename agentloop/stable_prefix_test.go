package agentloop_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/mind-vm/thinkit/agentloop"
	"github.com/mind-vm/thinkit/llm"
)

// What StablePrefix promises is what a cache mark costs money on: the next
// request really begins with it. State grows on every turn here, so the digest
// at the end never repeats.
func TestStablePrefixIsSentAgain(t *testing.T) {
	scripts := []string{"state.a = 1; log('one');", "state.b = 2; log('two');", "state.c = 3; log('three');", "answer('done');"}
	long := "log('" + strings.Repeat("x ", 1500) + "');"
	for name, tc := range map[string]struct {
		channel agentloop.Channel
		scripts []string
		budget  int
		want    []int
	}{
		// All but the digest.
		"tool": {channel: agentloop.ChannelTool, scripts: scripts, want: []int{2, 4, 6, 8}},
		// All in front of the newest script, which is elided next.
		"text": {scripts: scripts, want: []int{2, 2, 4, 6}},
		// Trimming moves everything behind the system prompt.
		"trimmed": {channel: agentloop.ChannelTool, scripts: []string{long, long, long, long, "answer('done');"}, budget: 6000},
	} {
		t.Run(name, func(t *testing.T) {
			var replies []llm.CompletionResponse
			for _, s := range tc.scripts {
				if tc.channel == agentloop.ChannelTool {
					replies = append(replies, toolReply("", s))
				} else {
					replies = append(replies, jsReply(s))
				}
			}
			r := newStepRig(replies...)
			r.cfg.Channel = tc.channel
			r.cfg.ContextBudget.MaxTokens = tc.budget
			r.run(t, "go")
			calls := r.fake.Calls()
			var got []int
			for i, c := range calls {
				got = append(got, c.StablePrefix)
				// The first trim cannot be foreseen by the request before it.
				if i+1 < len(calls) && (tc.budget == 0 || calls[i+1].StablePrefix != 1) {
					if n := c.StablePrefix; n > len(calls[i+1].Messages) || !reflect.DeepEqual(c.Messages[:n], calls[i+1].Messages[:n]) {
						t.Errorf("request %d does not begin with the %d messages said to be stable", i+1, n)
					}
				}
			}
			if tc.want != nil && !reflect.DeepEqual(got, tc.want) {
				t.Errorf("stable prefixes %v, want %v", got, tc.want)
			}
			if tc.budget > 0 && got[len(got)-1] != 1 {
				t.Errorf("stable prefixes %v: the last request was trimmed and must promise only the system prompt", got)
			}
		})
	}
}
