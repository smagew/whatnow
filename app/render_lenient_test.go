package main

import (
	"fmt"
	"path/filepath"
	"testing"
)

// A stage that a session has not finished writing (no verdict, no plan, no facts yet) does not break the page.
func TestAStageWithoutVerdictIsShown(t *testing.T) {
	e := isolate(t)
	src := filepath.Join(e.feats, "half", "feature.json")
	writeFile(t, src, encodeJSON(map[string]any{"title": "Half written", "projects": []any{"www"},
		"stages": []any{
			map[string]any{"n": 1, "title": "Agree on the scope", "verdict": "In progress", "plan": []any{"Ask"}, "facts": []any{[]any{"w", "Asking"}}},
			map[string]any{"n": 2, "title": "Then the work"}}}))
	d, err := load(src)
	if err != nil {
		t.Fatalf("a stage without verdict, plan and facts fails the page: %v", err)
	}
	s := d["stages"].([]any)[1].(map[string]any)
	eq(t, s["verdict"], any(""), "verdict")
	eq(t, len(s["facts"].([]any)), 0, "facts")
	for _, f := range collect(e.feats)["broken"].([]any) {
		t.Errorf("listed as broken: %v", f)
	}
}

// An open item written with "title" for "t", and without a reason, does not break the page: it is shown.
func TestAnOpenItemWithItsOwnKeysIsShown(t *testing.T) {
	e := isolate(t)
	src := filepath.Join(e.feats, "odd", "feature.json")
	writeFile(t, src, encodeJSON(map[string]any{"title": "Odd items", "projects": []any{"www"},
		"stages":   []any{map[string]any{"n": 1, "title": "One", "verdict": "In progress", "plan": []any{"a"}, "facts": []any{}}},
		"blockers": []any{map[string]any{"title": "Make the project", "todo": "make it", "proj": "www", "stage": 1, "who": "you"}}}))
	d, err := load(src)
	if err != nil {
		t.Fatalf("an open item with \"title\" fails the page: %v", err)
	}
	b := d["blockers"].([]any)[0].(map[string]any)
	eq(t, b["t"], any("Make the project"), "its text")
	eq(t, b["sev"], any("mid"), "sev")
	eq(t, b["why"], any(""), "why")
	if _, err := panelHTML(src, "/", true); err != nil {
		t.Fatalf("the page: %v", err)
	}
}

// An open item written without its stage or its projects is shown: under the current stage, with the projects of
// the work.
func TestAnOpenItemWithoutItsStageIsShown(t *testing.T) {
	e := isolate(t)
	src := filepath.Join(e.feats, "nostage", "feature.json")
	writeFile(t, src, encodeJSON(map[string]any{"title": "No stage", "projects": []any{"www", "api"},
		"stages": []any{
			map[string]any{"n": 1, "title": "Done", "verdict": "Done", "plan": []any{"a"}, "facts": []any{[]any{"y", "a"}}},
			map[string]any{"n": 2, "title": "Now", "verdict": "In progress", "plan": []any{"b"}, "facts": []any{[]any{"w", "b"}}}},
		"blockers": []any{map[string]any{"text": "Run the commands", "todo": "y", "who": "user", "proj": "api"}}}))
	d, err := load(src)
	if err != nil {
		t.Fatalf("an open item without a stage fails the page: %v", err)
	}
	b := d["blockers"].([]any)[0].(map[string]any)
	eq(t, fmt.Sprint(b["stage"]), "2", "the current stage")
	eq(t, len(b["proj"].([]any)), 1, "its project, as a word")
	eq(t, b["who"], any("you"), "who: user")
	eq(t, b["t"], any("Run the commands"), "its text")
	if _, err := panelHTML(src, "/", true); err != nil {
		t.Fatalf("the page: %v", err)
	}
}

// Facts a session wrote its own way are read: a plain text, {"kind","text"}, the words "done", "todo", "wip".
func TestFactsWrittenTheirOwnWayAreRead(t *testing.T) {
	e := isolate(t)
	src := filepath.Join(e.feats, "odd-facts", "feature.json")
	writeFile(t, src, encodeJSON(map[string]any{"title": "Odd facts", "projects": []any{"www"},
		"stages": []any{map[string]any{"n": 1, "title": "One", "verdict": "x", "plan": []any{"a"}, "facts": []any{
			"just a text",
			map[string]any{"kind": "done", "text": "as an object"},
			[]any{"done", "a word for y"},
			[]any{"wip", "a word for w"},
			[]any{"whatever", "an unknown word"},
			[]any{"y", "with a detail", "how it ended", "one too many"},
		}}}}))
	d, err := load(src)
	if err != nil {
		t.Fatalf("facts of another shape fail the page: %v", err)
	}
	var got []string
	for _, f := range d["stages"].([]any)[0].(map[string]any)["facts"].([]any) {
		l := f.([]any)
		got = append(got, fmt.Sprint(l[0])+" "+fmt.Sprint(l[1]))
	}
	eqList(t, got, []string{"q just a text", "y as an object", "y a word for y", "w a word for w", "q an unknown word", "y with a detail"})
	if _, err := panelHTML(src, "/", true); err != nil {
		t.Fatalf("the page: %v", err)
	}
}
