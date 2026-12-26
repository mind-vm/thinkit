package ext_test

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"sort"
	"strings"
	"testing"

	"github.com/mind-vm/thinkit/ext"
	"github.com/mind-vm/thinkit/sandbox"
)

type fakeReader struct{ got string }

func (f *fakeReader) Read(_ context.Context, name string, data []byte) (string, error) {
	if len(data) == 0 {
		return "", ext.ErrNoText
	}
	f.got = name + ":" + string(data)
	return "# " + strings.Repeat("ä", 40), nil
}

type memObjects map[string]string

func (m memObjects) List(_ context.Context, prefix string, limit int) ([]ext.ObjectInfo, bool, error) {
	var out []ext.ObjectInfo
	for k, v := range m {
		if strings.HasPrefix(k, prefix) {
			out = append(out, ext.ObjectInfo{Key: k, Size: int64(len(v))})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out[:min(len(out), limit)], len(out) > limit, nil
}
func (m memObjects) Get(_ context.Context, key string, _ int64) ([]byte, error) {
	if v, ok := m[key]; ok {
		return []byte(v), nil
	}
	return nil, fs.ErrNotExist
}
func (m memObjects) Put(_ context.Context, key string, data []byte) error {
	m[key] = string(data)
	return nil
}
func (m memObjects) Delete(_ context.Context, key string) error { delete(m, key); return nil }

func TestDocumentsPack(t *testing.T) {
	r := &fakeReader{}
	files := map[string]string{"a.pdf": "%PDF", "empty.pdf": ""}
	pack := ext.DocumentsPack(ext.DocumentsOptions{Reader: r, MaxTextBytes: 11, Open: func(_ context.Context, name string) ([]byte, error) {
		b, ok := files[name]
		if !ok {
			return nil, errors.New("there is no file " + name)
		}
		return []byte(b), nil
	}})
	sb := sandbox.New(pack)
	sb.SetPolicy(sandbox.DefaultPolicy{})
	if got := run(t, sb, `return readDocument("a.pdf");`); !strings.HasPrefix(got, `"# ääää\n\n[cut: the text has 82 bytes, these are the first 10]`) || r.got != "a.pdf:%PDF" {
		t.Errorf("got %s, the reader %q", got, r.got)
	}
	for script, want := range map[string]string{
		`readDocument("b.pdf")`:     "there is no file b.pdf",
		`readDocument("empty.pdf")`: "no text that could be read",
		`readDocument("")`:          "is required",
	} {
		if msg := runErr(t, sb, "return "+script+";"); !strings.Contains(msg, want) {
			t.Errorf("%s: %q", script, msg)
		}
	}
	if s := pack.Funcs[0]; !s.Untrusted {
		t.Error("the text of a document is not marked as somebody else's")
	}
}

func TestStoragePack(t *testing.T) {
	store := memObjects{"t7/a.txt": "one", "t7/b/c.txt": "two", "t70/x": "other", "secret": "other"}
	local := map[string]string{"in.bin": "\x00\xff"}
	approver := &recordingApprover{answer: true}
	opts := ext.StorageOptions{Store: store, Prefix: "/t7/",
		ReadLocal:  func(_ context.Context, name string) ([]byte, error) { return []byte(local[name]), nil },
		WriteLocal: func(_ context.Context, name string, b []byte) error { local[name] = string(b); return nil }}
	sb := sandbox.New(ext.StoragePack(opts))
	sb.SetPolicy(sandbox.DefaultPolicy{})
	sb.SetGate(sandbox.GateConfig{Approvals: sandbox.AskForApproval(approver)})

	if got := run(t, sb, `return storage.list().objects.map(o => o.key + o.size).join();`); got != `"a.txt3,b/c.txt3"` {
		t.Errorf("list: %s", got)
	}
	if got := run(t, sb, `return storage.list("b/").objects.length + storage.read("b/c.txt");`); got != `"1two"` {
		t.Errorf("read: %s", got)
	}
	if len(approver.asked) != 0 {
		t.Errorf("asked about reading: %v", approver.asked)
	}
	// Nothing leads out of the prefix.
	for _, k := range []string{"../secret", "/secret", "a/../../secret", "", ".", "a//b", "a\nb", "a/"} {
		q, _ := json.Marshal(k)
		for _, f := range []string{"read(" + string(q) + ")", "write(" + string(q) + `, "x")`, "delete(" + string(q) + ")", `upload("in.bin", ` + string(q) + ")", "download(" + string(q) + `, "o")`} {
			if msg := runErr(t, sb, "return storage."+f+";"); !strings.Contains(msg, "is no key") && !strings.Contains(msg, "must be a text") {
				t.Errorf("%s: %q", f, msg)
			}
		}
	}
	for _, p := range []string{"../", "/", "a/../.."} {
		if msg := runErr(t, sb, `return storage.list("`+p+`");`); !strings.Contains(msg, "no beginning") {
			t.Errorf("list %s: %q", p, msg)
		}
	}
	if len(approver.asked) != 0 {
		t.Errorf("asked about what cannot be done: %v", approver.asked)
	}
	run(t, sb, `storage.write("n.txt", ""); storage.upload("in.bin", "up.bin"); storage.download("up.bin", "out.bin"); return storage.delete("a.txt");`)
	if store["t7/up.bin"] != "\x00\xff" || local["out.bin"] != "\x00\xff" {
		t.Errorf("a binary file changed on the way: %q, %q", store["t7/up.bin"], local["out.bin"])
	}
	if _, ok := store["t7/a.txt"]; ok || store["secret"] != "other" || store["t70/x"] != "other" {
		t.Errorf("store = %v", store)
	}
	if len(approver.asked) != 4 || !strings.Contains(approver.asked[3], "for good") {
		t.Errorf("asked: %v", approver.asked)
	}
	if msg := runErr(t, sb, `return storage.read("up.bin");`); !strings.Contains(msg, "is no text") {
		t.Errorf("binary: %q", msg)
	}
	if msg := runErr(t, sb, `return storage.read("gone");`); !strings.Contains(msg, `there is no object "gone"`) {
		t.Errorf("missing: %q", msg)
	}
	opts.ReadOnly = true
	for _, f := range ext.StoragePack(opts).Funcs {
		if f.Class == sandbox.Irreversible || f.Name == "storage.write" || f.Name == "storage.upload" {
			t.Errorf("read-only offers %s", f.Name)
		}
	}
}

// A simulated run has its own store and never touches the real one.
func TestStorageSimulation(t *testing.T) {
	st, err := sandbox.NewSimState(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(st.Put("storage/t/a", "seed"), st.Put("documents/x.pdf", "text")); err != nil {
		t.Fatal(err)
	}
	store := memObjects{}
	sb := sandbox.New(ext.StoragePack(ext.StorageOptions{Store: store, Prefix: "t"}), ext.DocumentsPack(ext.DocumentsOptions{}))
	sb.SetPolicy(sandbox.AllowAll)
	sb.SetGate(sandbox.GateConfig{Simulation: &sandbox.Simulation{State: st}})
	if got := run(t, sb, `storage.write("b", "new"); storage.delete("a"); return storage.list().objects.map(o => o.key).join() + storage.read("b") + readDocument("x.pdf");`); got != `"bnewtext"` {
		t.Errorf("got %s", got)
	}
	if len(store) != 0 {
		t.Errorf("the real store has %v", store)
	}
}
