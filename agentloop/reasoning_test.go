package agentloop

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mind-vm/thinkit/llm"
)

func step(kind, content string, args any) RunStep {
	b, _ := json.Marshal(args)
	return RunStep{StepType: kind, Content: content, ToolArgs: b}
}

func TestReasoningGoesBackWithTheReply(t *testing.T) {
	run := []RunStep{
		step("user", "do it", nil),
		step("execute_js", "a()", assistantTurnArgs{Reply: fenceScript("a()"), Reasoning: "first a"}),
		step("execute_js_result", "1", resultArgs{Vars: "x: int"}),
		step("execute_js", "say()", assistantTurnArgs{Reply: fenceScript("say()"), Reasoning: "a wrong idea"}),
		step("execute_js_result", "Error: script check: no", resultArgs{Refused: true}),
	}
	got := toToolChannel(runHistory(run), "python")
	if len(got) != 5 {
		t.Fatalf("%d messages: %+v", len(got), got)
	}
	if got[1].Reasoning != "first a" || got[3].Reasoning != "" {
		t.Errorf("reasoning %q and %q, want it for the first script and none for the refused one", got[1].Reasoning, got[3].Reasoning)
	}
	if got[2].Role != "tool" || !strings.HasSuffix(got[2].Content, "1\n\n"+varsNotice+"\nx: int]") {
		t.Errorf("the result does not say what the variables are: %+v", got[2])
	}
	if strings.Contains(got[4].Content, varsNotice) {
		t.Errorf("unchanged variables are told again: %q", got[4].Content)
	}

	later, _ := rehydrateHistory(run, 0)
	if later[1].Reasoning != "first a" || !strings.Contains(later[2].Content, "x: int") {
		t.Errorf("a later run does not see it: %+v", later[1:3])
	}
}

func TestCostCountsReasoning(t *testing.T) {
	est := func(s string) int { return len(s) }
	if with, without := cost(est, llm.Message{Content: "ab", Reasoning: "cde"}), cost(est, llm.Message{Content: "ab"}); with != without+3 {
		t.Errorf("%d and %d", with, without)
	}
}
