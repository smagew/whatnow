package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The chat knows what a turn took (files read and edited, pictures looked at, programs run: never the arguments
// of a command), shows what the session does while it works, and shows or opens only the files of the turn.
func TestTheChatKnowsWhatATurnTook(t *testing.T) {
	e := withDemo(t)
	sid := "88888888-bbbb"
	pic := filepath.Join(e.home, "shot.png")
	src := filepath.Join(e.home, "order.go")
	secret := filepath.Join(e.home, "secret.txt")
	for _, f := range []string{pic, src, secret} {
		must(t, os.WriteFile(f, []byte("x"), 0o644))
	}
	row := func(role, ts string, content ...any) []byte {
		return append(encodeJSON(map[string]any{"type": role, "timestamp": ts, "message": map[string]any{"role": role, "content": content}}), '\n')
	}
	txt := func(s string) any { return map[string]any{"type": "text", "text": s} }
	use := func(name string, in map[string]any) any {
		return map[string]any{"type": "tool_use", "id": "t", "name": name, "input": in}
	}
	res := map[string]any{"type": "tool_result", "tool_use_id": "t", "content": "ok"}
	var rows []byte
	rows = append(rows, row("user", "2026-05-01T10:00:00Z", txt("Why is the total zero? Look at the picture."))...)
	rows = append(rows, row("assistant", "2026-05-01T10:00:05Z", txt("Looking."), use("Read", map[string]any{"file_path": pic}))...)
	rows = append(rows, row("user", "2026-05-01T10:00:06Z", res)...)
	rows = append(rows, row("assistant", "2026-05-01T10:00:10Z", use("Read", map[string]any{"file_path": src}), use("Bash", map[string]any{"command": "go test ./pricing -run Secret --token=abc123"}))...)
	rows = append(rows, row("user", "2026-05-01T10:00:20Z", res)...)
	rows = append(rows, row("assistant", "2026-05-01T10:00:30Z", use("Edit", map[string]any{"file_path": src}))...)
	rows = append(rows, row("user", "2026-05-01T10:00:31Z", res)...)
	rows = append(rows, row("assistant", "2026-05-01T10:00:48Z", txt("It is priced before the postal code is known."))...)
	writeFile(t, filepath.Join(e.claude, "projects", "-x", sid+".jsonl"), rows)

	items := chat(sid)["items"].([]map[string]any)
	last := items[len(items)-1]
	eq(t, last["who"], any("a"))
	eq(t, last["took"], any(int64(48000)), "from the user's message to the answer")
	steps := last["steps"].([]step)
	var got []string
	for _, s := range steps {
		got = append(got, s.Kind+" "+s.What)
	}
	eqList(t, got, []string{"look shot.png", "read order.go", "run go test", "edit order.go"}, "the steps of the turn")
	eq(t, steps[0].Path, pic, "the path of the picture")
	if strings.Contains(string(encodeJSON(chat(sid))), "abc123") || strings.Contains(string(encodeJSON(chat(sid))), "Secret") {
		t.Error("the arguments of a command reached the chat")
	}
	if chat(sid)["live"] != nil {
		t.Error("nothing is going on, yet the chat says the session works")
	}

	// the session works: the line about it, with what it has done in this turn so far
	rows = append(rows, row("user", "2026-05-01T10:05:00Z", txt("And the button?"))...)
	rows = append(rows, row("assistant", "2026-05-01T10:05:04Z", use("Read", map[string]any{"file_path": src}))...)
	writeFile(t, filepath.Join(e.claude, "projects", "-x", sid+".jsonl"), rows)
	e.session(sid, "work", "demo-feature")
	live, _ := chat(sid)["live"].(map[string]any)
	if live == nil {
		t.Fatal("the session works, and the chat does not say so")
	}
	eq(t, len(live["steps"].([]step)), 1, "one step so far")
	eq(t, live["state"], any("work"))

	// only the files of the conversation are shown or opened, and only to the app window
	eq(t, turnFile(sid, pic), pic)
	eq(t, turnFile(sid, secret), "", "a file the session did not touch")
	eq(t, turnFile(sid, "../shot.png"), "", "not a full path")
	get := func(h handler, path string) int {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7777"+path, nil))
		return w.Code
	}
	q := "/api/turnfile?session=" + sid + "&path="
	eq(t, get(handler{local: true}, q+url.QueryEscape(pic)), 200, "the picture, in the app window")
	eq(t, get(handler{port: 7777}, q+url.QueryEscape(pic)), 404, "not on the plain port")
	eq(t, get(handler{local: true}, q+url.QueryEscape(secret)), 404, "another file")
	eq(t, get(handler{local: true}, q+url.QueryEscape(src)), 404, "not a picture")
}
