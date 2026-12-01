package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The id of a work is made once, stays when the page is rewritten, and is not the id of another work.
func TestAWorkHasALastingID(t *testing.T) {
	e := withDemo(t)
	id := workID("demo-feature")
	if !uuidRe.MatchString(id) {
		t.Fatalf("not a UUID: %q", id)
	}
	eq(t, workID("demo-feature"), id, "asked again")
	// a session rewrites feature.json whole: the id is not in it, so it stays
	src := filepath.Join(e.feats, "demo-feature", "feature.json")
	must(t, os.WriteFile(src, mustRead(t, src), 0o644))
	eq(t, workID("demo-feature"), id, "after the page was rewritten")
	eq(t, slugOfID(id), "demo-feature")
	eq(t, slugOfID(strings.ToUpper(id)), "demo-feature", "upper case")
	eq(t, slugOfID(newUUID()), "", "an id nobody has")
	eq(t, workID("no-such-work"), "", "no work, no id")
	eq(t, workID("../x"), "", "not a slug")

	// another work: another id; the folder of the first gone and made again under the same name: a new id
	other := filepath.Join(e.feats, "second")
	must(t, os.MkdirAll(other, 0o755))
	must(t, os.WriteFile(filepath.Join(other, "feature.json"), mustRead(t, src), 0o644))
	if workID("second") == id {
		t.Error("two works with one id")
	}
	body := mustRead(t, src)
	must(t, os.RemoveAll(filepath.Join(e.feats, "demo-feature")))
	eq(t, slugOfID(id), "", "the work is gone")
	must(t, os.MkdirAll(filepath.Join(e.feats, "demo-feature"), 0o755))
	must(t, os.WriteFile(src, body, 0o644))
	if workID("demo-feature") == id {
		t.Error("a new work under an old name got the old id")
	}
}

func TestTheLinkOfAWork(t *testing.T) {
	id := "3f2b8c1e-9a4d-4e6f-8b7a-0c1d2e3f4a5b"
	for link, want := range map[string]string{
		"whatnow://work/" + id:                  id,
		"whatnow://work/" + id + "/":            id,
		"WHATNOW://work/" + strings.ToUpper(id): id,
		"whatnow:work/" + id:                    id,
		"whatnow://work/" + id + "?from=web":    id,
		"whatnow://work/":                       "",
		"whatnow://work/demo-feature":           "",
		"whatnow://work/../../etc/passwd":       "",
		"whatnow://other/" + id:                 "",
		"https://example.test/work/" + id:       "",
		"whatnow://work/" + id + "/../x":        "",
		"":                                      "",
	} {
		got, _ := linkID(link)
		eq(t, got, want, link)
	}
}

// A link the system hands to the app: the main window is asked to show the work; a work in a window of its own
// comes to the front there; an id nobody has is said on a page; anything else is ignored.
func TestALinkOpensTheWork(t *testing.T) {
	withDemo(t)
	_, mains, _ := fakeWindows(t)
	id := workID("demo-feature")
	link := workLink("demo-feature")
	eq(t, link, "whatnow://work/"+id)

	if !openWorkLink(link) {
		t.Fatal("the link was not taken")
	}
	slug, ok := taken(winFile("main.goto"))
	eq(t, slug, "demo-feature", "the main window is asked for the work")
	eq(t, ok, true)

	touchFile(winFile("demo-feature.json")) // it is open in a window of its own
	openWorkLink(link)
	if !exists(winFile("demo-feature.focus")) || exists(winFile("main.goto")) {
		t.Error("the separate window of the work should come to the front, and the main one stay as it is")
	}
	must(t, os.Remove(winFile("demo-feature.json")))

	gone := newUUID()
	openWorkLink("whatnow://work/" + gone)
	got, _ := taken(winFile("main.nolink"))
	eq(t, got, gone, "an id nobody has is shown as such")

	if openWorkLink("whatnow://work/../../x") || openWorkLink("file:///etc/passwd") || exists(winFile("main.goto")) {
		t.Error("something that is not a link to a work was acted on")
	}

	// the link came to the window of one work while the main window is closed: the main window is started
	soloSlug = "demo-feature"
	_ = os.Remove(winFile("main.json"))
	openWorkLink(link)
	eq(t, *mains, 1, "the main window is started")

	// in a browser: the address with the id leads to the page of the work
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		handler{port: 7777}.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7777"+path, nil))
		return w
	}
	w := get("/w/" + id)
	eq(t, w.Code, 200)
	contains(t, w.Body.String(), `location.replace("/f/demo-feature/")`, "leads to the page")
	w = get("/w/" + gone)
	eq(t, w.Code, 404)
	contains(t, w.Body.String(), "not on this computer", "said plainly")
	w = get("/w/%3Cscript%3E")
	eq(t, w.Code, 404)
	if strings.Contains(w.Body.String(), "<script>") {
		t.Error("what was in the address is on the page")
	}
	for _, m := range featuresList()["features"].([]map[string]any) {
		if m["id"] == "demo-feature" {
			eq(t, m["link"], any(link), "the list of works has the link")
		}
	}
}
