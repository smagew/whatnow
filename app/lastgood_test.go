package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A session rewrites its page with a mistake ("interface {} is []interface {}, not map"): the dashboard keeps
// showing the last version that could be read, says on that page what is wrong, and the session is told at once.
func TestAPageWrittenWithAMistakeShowsThePreviousOne(t *testing.T) {
	e := withDemo(t)
	src := e.demoSrc()
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		handler{local: true}.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7777"+path, nil))
		return w
	}
	eq(t, get("/f/demo-feature/").Code, 200, "a good page")
	good := string(mustRead(t, src))

	// the mistake of the report: a stage written as a list
	d := readMap(src)
	d["stages"] = append(d["stages"].([]any), []any{"3", "a stage as a list"})
	writeFile(t, src, encodeJSON(d))
	if _, err := load(src); err == nil {
		t.Fatal("the file with the mistake was read: the test does not test anything")
	}

	w := get("/f/demo-feature/")
	eq(t, w.Code, 200, "the page is still there")
	contains(t, w.Body.String(), "readError", "and says what is wrong")
	for _, f := range collect(e.feats)["broken"].([]any) {
		t.Errorf("the home page lists it as broken: %v", f)
	}
	if strings.Contains(get("/api/panel?feature=demo-feature").Body.String(), `"error"`) {
		t.Error("the open page, refreshing, gets an error instead of the previous version")
	}
	eq(t, string(mustRead(t, filepath.Join(filepath.Dir(src), ".last-good.json"))), good, "the last good version is kept as it was")

	// the session that wrote it is told, with what is wrong and what to do
	msg := pageMistake("Write", map[string]any{"file_path": src})
	contains(t, msg, "cannot be read", "the message")
	contains(t, msg, "SCHEMA.md", "where the format is")
	eq(t, pageMistake("Write", map[string]any{"file_path": filepath.Join(e.home, "other", "feature.json")}), "", "not a page of the dashboard")
	eq(t, pageMistake("Read", map[string]any{"file_path": src}), "", "reading is not writing")

	// fixed: the new version is shown, the note goes
	must(t, os.WriteFile(src, []byte(good), 0o644))
	eq(t, pageMistake("Edit", map[string]any{"file_path": src}), "", "nothing to say about a good file")
	if strings.Contains(get("/f/demo-feature/").Body.String(), `"readError"`) {
		t.Error("the note stays after the file was fixed")
	}

	// a work that was never readable has nothing to show instead: it stays listed as broken
	bad := filepath.Join(e.feats, "never-good")
	must(t, os.MkdirAll(bad, 0o755))
	must(t, os.WriteFile(filepath.Join(bad, "feature.json"), []byte(`{"title": "x", "stages": [[1]]}`), 0o644))
	n := 0
	for _, f := range collect(e.feats)["broken"].([]any) {
		if f.(map[string]any)["id"] == "never-good" {
			n++
		}
	}
	eq(t, n, 1, "listed as broken")
}
