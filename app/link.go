package main

// A work has a lasting id of its own, and a link that opens it in the app: whatnow://work/<id>.
//
// The slug of a work (the name of its folder) is not such an id: another work can take it after the folder is
// gone, and a session can name its work as an existing one. The id is a UUID the dashboard makes once and keeps in
// a file of its own next to feature.json (a session rewrites feature.json whole, and would lose it). It does not
// change when the work is renamed and is never given twice.
//
// The link is of this computer: the works are local, so another computer has no work with that id.

import (
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	uuidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	linkRe = regexp.MustCompile(`(?i)^whatnow:(?://)?work/([0-9a-f-]{36})/?(?:[?#].*)?$`)
)

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80 // version 4, variant 1
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func idFile(slug string) string { return filepath.Join(featuresDir(), slug, "id") }

// workID is the id of a work; it is made the first time it is asked for. "" when there is no such work.
func workID(slug string) string {
	if !slugRe.MatchString(slug) || !isFile(filepath.Join(featuresDir(), slug, "feature.json")) {
		return ""
	}
	if id := strings.TrimSpace(string(readFile(idFile(slug)))); uuidRe.MatchString(id) {
		return id
	}
	id := newUUID()
	if atomicWrite(idFile(slug), []byte(id+"\n")) != nil {
		return ""
	}
	return id
}

// slugOfID finds the work with this id, "" when this computer has none.
func slugOfID(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	if !uuidRe.MatchString(id) {
		return ""
	}
	es, _ := os.ReadDir(featuresDir())
	for _, e := range es {
		if e.IsDir() && slugRe.MatchString(e.Name()) && strings.TrimSpace(string(readFile(idFile(e.Name())))) == id &&
			isFile(filepath.Join(featuresDir(), e.Name(), "feature.json")) {
			return e.Name()
		}
	}
	return ""
}

func workLink(slug string) string {
	if id := workID(slug); id != "" {
		return "whatnow://work/" + id
	}
	return ""
}

// linkID reads the id out of a link (whatnow://work/<id>); ok is false for anything else.
func linkID(link string) (string, bool) {
	m := linkRe.FindStringSubmatch(strings.TrimSpace(link))
	if m == nil || !uuidRe.MatchString(strings.ToLower(m[1])) {
		return "", false
	}
	return strings.ToLower(m[1]), true
}

// openWorkLink acts on a link the system handed to the app. The work that is open in a window of its own comes to the
// front there; any other is shown by the main window. The request is left as a file for the window that has to
// act (winWatch), like every other request between the windows: the link may come to any process of the app, and
// before its page is there.
func openWorkLink(link string) bool {
	id, ok := linkID(link)
	if !ok {
		return false
	}
	slug := slugOfID(id)
	if slug != "" && soloOpen(slug) {
		touchFile(winFile(slug + ".focus"))
		return true
	}
	_ = os.MkdirAll(winDir(), 0o755)
	if slug != "" {
		_ = os.WriteFile(winFile("main.goto"), []byte(slug), 0o644)
	} else {
		_ = os.WriteFile(winFile("main.nolink"), []byte(id), 0o644) // said on a page: no such work here
	}
	if soloSlug != "" && !fresh(winFile("main.json")) {
		_ = startMain()
	}
	return true
}

// noWorkPage is what a link to a work this computer does not have shows.
func noWorkPage(id string) string {
	return `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>whatnow: no such work</title>` +
		`<style>body{margin:0;min-height:100vh;display:grid;place-items:center;background:#eef1ee;color:#17231d;font:15px/1.5 system-ui,sans-serif}` +
		`main{max-width:460px;padding:24px}h1{font-size:20px;margin:0 0 8px}p{margin:0 0 14px;color:#4b5a52}code{font:13px ui-monospace,Menlo,monospace;overflow-wrap:anywhere}` +
		`a{color:#1f5fd0;font-weight:600}</style></head><body><main><h1>This work is not on this computer</h1>` +
		`<p>The link names a work by its id, <code>` + id + `</code>, and no work here has it. A link to a work opens on the computer the work was made on; it may also have been deleted.</p>` +
		`<p><a href="/">All the work</a></p></main></body></html>`
}
