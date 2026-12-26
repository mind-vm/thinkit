package llm

import (
	"encoding/json"
	"testing"
)

func TestImagesOnTheWire(t *testing.T) {
	image := []Image{{MIMEType: "image/png", Data: []byte("png")}}
	got, err := json.Marshal(buildMessages([]Message{{Role: "user", Content: "look", Images: image}, {Role: "user", Content: "text"}, {Role: "assistant", ToolCalls: []ToolCall{{ID: "1", Name: "f"}}}}))
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"role":"user","content":[{"type":"text","text":"look"},{"type":"image_url","image_url":{"url":"data:image/png;base64,cG5n"}}]},` +
		`{"role":"user","content":"text"},{"role":"assistant","content":null,"tool_calls":[{"id":"1","type":"function","function":{"name":"f","arguments":""}}]}]`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
