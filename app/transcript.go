package main

// What a session is about, read from its Claude Code transcript (~/.claude/projects/*/<id>.jsonl).

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	tailBytes = 600 * 1024
	fullChars = 6000 // characters of the last reply shown on a feature page
)

var (
	sidRe     = regexp.MustCompile(`^[0-9a-fA-F-]{8,64}$`)
	noiseOpen = regexp.MustCompile(`<(system-reminder|pasted_content|command-[a-z]+|local-command[a-z-]*|agent-message|task-notification)[^>]*>`)
	listMark  = regexp.MustCompile(`(?m)^\s{0,3}(?:#{1,6}|[-*])\s+`)
	spaces    = regexp.MustCompile(`[\s\p{Z}]+`)
	blankRuns = regexp.MustCompile(`\n{3,}`)
)

// stripNoise removes the blocks Claude Code adds around a message (reminders, pasted text, commands).
// RE2 has no back-references, so the closing tag is looked for by hand.
func stripNoise(t string) string {
	var out strings.Builder
	for {
		loc := noiseOpen.FindStringSubmatchIndex(t)
		if loc == nil {
			out.WriteString(t)
			return out.String()
		}
		name := t[loc[2]:loc[3]]
		rest := t[loc[1]:]
		end := -1
		for from := 0; ; {
			i := strings.Index(rest[from:], "</"+name)
			if i < 0 {
				break
			}
			j := strings.IndexByte(rest[from+i:], '>')
			if j < 0 {
				break
			}
			end = from + i + j + 1
			break
		}
		if end < 0 { // not closed: keep the tag as text and go on after it
			out.WriteString(t[:loc[1]])
			t = rest
			continue
		}
		out.WriteString(t[:loc[0]])
		t = rest[end:]
	}
}

func clean(t string) string {
	t = stripNoise(t)
	t = strings.ReplaceAll(strings.ReplaceAll(t, "**", ""), "`", "")
	t = listMark.ReplaceAllString(t, "")
	return strings.TrimSpace(spaces.ReplaceAllString(t, " "))
}

// full is a reply as it was written: line breaks and markdown stay, the page formats them.
func full(t string) string {
	t = strings.TrimSpace(blankRuns.ReplaceAllString(stripNoise(t), "\n\n"))
	if r := []rune(t); len(r) > fullChars {
		return strings.TrimRight(string(r[:fullChars]), " \t\n\r") + " …"
	}
	return t
}

func stamp(row map[string]any, def int64) int64 {
	s, _ := row["timestamp"].(string)
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return def
	}
	return t.UnixMilli()
}

func msgText(m map[string]any) string {
	switch c := m["content"].(type) {
	case string:
		return c
	case []any:
		var parts []string
		for _, x := range c {
			if p, ok := x.(map[string]any); ok && p["type"] == "text" {
				s, _ := p["text"].(string)
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, " ")
	}
	return ""
}

// queuedText: a message the user typed while Claude was working. Claude Code does not write it as a user row: it
// is an attachment of type queued_command (so are task notifications and messages of other sessions, which are
// not the user's words and are left out).
func queuedText(row map[string]any) string {
	a, _ := row["attachment"].(map[string]any)
	if a == nil || a["type"] != "queued_command" || a["commandMode"] != "prompt" || truthy(a["isMeta"]) {
		return ""
	}
	if o, _ := a["origin"].(map[string]any); o == nil || o["kind"] != "human" {
		return ""
	}
	return msgText(map[string]any{"content": a["prompt"]})
}

func realUser(t string) bool {
	return len([]rune(t)) > 3 && typed(t)
}

// typed says whether a user row is something the user wrote, however short ("ok"), and not what Claude Code
// puts into the conversation itself: a note about a picture that was read, a notice of a background task.
func typed(t string) bool {
	if t == "" {
		return false
	}
	for _, p := range []string{"This session is being continued", "Another Claude session", "Base directory for this skill",
		"[Image:", "[SYSTEM NOTIFICATION", "[Request interrupted"} {
		if strings.HasPrefix(t, p) {
			return false
		}
	}
	return true
}

type chatLine struct {
	who  string
	text string
	t    int64
	// for an answer: what the turn took (see step), and how long it went on
	steps []step
	took  int64
}

// step is one thing Claude did in a turn, for the chat: "read git.go", "ran go test". For a command only the
// program is kept, never its arguments (they hold paths, texts and secrets): the same rule as in the hook.
type step struct {
	T    int64  `json:"t"`
	Kind string `json:"kind"` // read, look (a picture), edit, run, search, web, agent, tool
	What string `json:"what"`
	Path string `json:"path,omitempty"` // of a file that was read, looked at or edited
}

var picExt = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true}

// stepsOf are the tool calls of one assistant row.
func stepsOf(m map[string]any, at int64) []step {
	var out []step
	c, _ := m["content"].([]any)
	for _, x := range c {
		p, _ := x.(map[string]any)
		if p == nil || p["type"] != "tool_use" {
			continue
		}
		name, _ := p["name"].(string)
		in, _ := p["input"].(map[string]any)
		path := str(in, "file_path")
		if path == "" {
			path = str(in, "notebook_path")
		}
		s := step{T: at, Kind: "tool", What: name}
		switch name {
		case "Read":
			s.Kind, s.What, s.Path = "read", filepath.Base(path), path
			if picExt[strings.ToLower(filepath.Ext(path))] {
				s.Kind = "look"
			}
		case "Edit", "Write", "MultiEdit", "NotebookEdit":
			s.Kind, s.What, s.Path = "edit", filepath.Base(path), path
		case "Bash":
			s.Kind, s.What = "run", programOf(str(in, "command"))
		case "Grep", "Glob":
			s.Kind, s.What = "search", ""
		case "WebFetch", "WebSearch":
			s.Kind, s.What = "web", ""
		case "Agent", "Task":
			s.Kind, s.What = "agent", ""
		}
		if (s.Kind == "read" || s.Kind == "look" || s.Kind == "edit") && path == "" {
			continue
		}
		out = append(out, s)
	}
	return out
}

type transcript struct {
	First, LastU, LastA, Said string
	Mtime, SaidT              int64
	// How full its context is: the input of the latest reply (input + cache creation + cache read, as Claude Code
	// counts it for the status line), and the model that answered.
	Ctx   int64
	Model string
	Chat  []chatLine
	// The turn that is going on, or the last one: when it began (the user's message) and what was done in it.
	TurnT int64
	Turn  []step
	// Where the session works, from the "environment" snapshots Claude Code writes into the transcript:
	// the working directory now, the directories added to it (--add-dir, /add-dir), and the other working
	// directories it was in lately, newest first.
	Root    string // the folder it was started in
	Dir     string
	AddDirs []string
	Seen    []string
}

// tilde shortens a path under the home folder, as people write it.
func tilde(p string) string {
	if h := userHome(); h != "" && (p == h || strings.HasPrefix(p, h+"/")) {
		return "~" + p[len(h):]
	}
	return p
}

// noteEnv takes the working directories out of one transcript row, when it is an environment snapshot.
func (t *transcript) noteEnv(row map[string]any) {
	a, _ := row["attachment"].(map[string]any)
	if a == nil || a["type"] != "environment" {
		return
	}
	snap, _ := a["snapshot"].(map[string]any)
	dir := str(snap, "workingDirectory")
	if dir == "" {
		return
	}
	if t.Dir != "" && t.Dir != dir {
		seen := []string{t.Dir}
		for _, d := range t.Seen {
			if d != t.Dir && d != dir {
				seen = append(seen, d)
			}
		}
		if len(seen) > 6 {
			seen = seen[:6]
		}
		t.Seen = seen
	} else if t.Dir == "" {
		t.Seen = nil
	}
	t.Dir = dir
	for i, d := range t.Seen { // back in a folder it was in before: that one is "now", not "before"
		if d == dir {
			t.Seen = append(t.Seen[:i], t.Seen[i+1:]...)
			break
		}
	}
	t.AddDirs = nil
	if l, ok := snap["additionalWorkingDirectories"].([]any); ok {
		for _, x := range l {
			if s, _ := x.(string); s != "" {
				t.AddDirs = append(t.AddDirs, s)
			}
		}
	}
}

type cacheItem struct {
	path  string
	mtime int64
	size  int64
	info  *transcript
}

var (
	tcache   = map[string]cacheItem{}
	tcacheMu sync.Mutex
)

func findTranscript(sid string) string {
	tcacheMu.Lock()
	hit, ok := tcache[sid]
	tcacheMu.Unlock()
	if ok && isFile(hit.path) {
		return hit.path
	}
	base := filepath.Join(claudeHome(), "projects")
	dirs, err := os.ReadDir(base)
	if err != nil {
		return ""
	}
	for _, d := range dirs {
		if p := filepath.Join(base, d.Name(), sid+".jsonl"); isFile(p) {
			return p
		}
	}
	return ""
}

func rowOf(line []byte) (map[string]any, map[string]any) {
	row, _ := parseJSON(line).(map[string]any)
	if row == nil {
		return nil, nil
	}
	m, _ := row["message"].(map[string]any)
	if m == nil {
		m = map[string]any{}
	}
	return row, m
}

// transcriptInfo says how a session started, what the user asked last, what Claude said last, and the recent
// conversation. Cached until the file changes; only the head and the last 600 KB are read.
func transcriptInfo(sid string) *transcript {
	if !sidRe.MatchString(sid) {
		return nil
	}
	path := findTranscript(sid)
	if path == "" {
		return nil
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil
	}
	mtime, size := st.ModTime().UnixNano(), st.Size()
	tcacheMu.Lock()
	hit, ok := tcache[sid]
	tcacheMu.Unlock()
	if ok && hit.path == path && hit.mtime == mtime && hit.size == size {
		return hit.info
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	info := &transcript{Mtime: st.ModTime().UnixMilli()}
	info.SaidT = info.Mtime
	r := bufio.NewReaderSize(f, 1<<16)
	for i := 0; i <= 400 && info.First == ""; i++ {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			row, m := rowOf(line)
			if info.Root == "" { // the folder the session was started in
				info.Root = str(row, "cwd")
			}
			if m != nil && m["role"] == "user" {
				if t := clean(msgText(m)); realUser(t) {
					info.First = t
				}
			}
		}
		if err != nil {
			break
		}
	}
	start := size - tailBytes
	if start < 0 {
		start = 0
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return nil
	}
	buf, err := io.ReadAll(f)
	if err != nil {
		return nil
	}
	lines := bytes.Split(buf, []byte("\n"))
	if start > 0 && len(lines) > 0 {
		lines = lines[1:] // the first line is cut in the middle
	}
	for i := len(lines) - 1; i >= 0 && (info.LastU == "" || info.LastA == ""); i-- {
		row, m := rowOf(lines[i])
		if row == nil {
			continue
		}
		raw := msgText(m)
		t := clean(raw)
		if m["role"] == "assistant" && t != "" && info.LastA == "" {
			info.LastA, info.Said, info.SaidT = t, full(raw), stamp(row, info.Mtime)
		} else if m["role"] == "user" && realUser(t) && info.LastU == "" {
			info.LastU = t
		} else if q := clean(queuedText(row)); realUser(q) && info.LastU == "" {
			info.LastU = q
		}
	}
	for i := len(lines) - 1; i >= 0; i-- {
		_, m := rowOf(lines[i])
		if m == nil || m["role"] != "assistant" {
			continue
		}
		u, _ := m["usage"].(map[string]any)
		if n := num(u["input_tokens"]) + num(u["cache_creation_input_tokens"]) + num(u["cache_read_input_tokens"]); n > 0 {
			info.Ctx, info.Model = n, str(m, "model")
			break
		}
	}
	// The recent conversation, for the chat window: what the user typed and what Claude answered. A text that
	// Claude follows with a tool call is a note made on the way, not an answer: it is left out, except the
	// newest one, which is all there is to show while a long turn runs.
	var chat []chatLine
	var at int64
	var note *chatLine
	locked := true
	var turn []step // what Claude did since the user last wrote
	var turnT int64 // when that was
	// said adds what the user wrote. Claude Code sometimes writes a message typed during a turn twice, as a queued
	// one and as a user row: the second copy is left out.
	said := func(text string) {
		for i := len(chat) - 1; i >= 0 && i >= len(chat)-12; i-- {
			if chat[i].who == "u" && chat[i].text == text && at-chat[i].t < 30*60*1000 {
				return
			}
		}
		chat = append(chat, chatLine{who: "u", text: text, t: at})
	}
	for _, line := range lines {
		row, m := rowOf(line)
		if row == nil {
			continue
		}
		if row["type"] == "attachment" {
			info.noteEnv(row)
			if q := queuedText(row); realUser(clean(q)) {
				if s := stamp(row, at); s > at {
					at = s
				}
				said(runes(full(q), 2000))
				turn, turnT = nil, at // a message typed while Claude worked: what follows is done for it
			}
			continue
		}
		role, _ := m["role"].(string)
		if (role != "user" && role != "assistant") || truthy(row["isSidechain"]) {
			continue
		}
		types := map[string]bool{}
		if c, ok := m["content"].([]any); ok {
			for _, x := range c {
				if p, ok := x.(map[string]any); ok {
					s, _ := p["type"].(string)
					types[s] = true
				}
			}
		}
		raw := msgText(m)
		t := clean(raw)
		if s := stamp(row, at); s > at {
			at = s // file order is the order of the conversation
		}
		if role == "assistant" {
			if len(turn) < 80 {
				turn = append(turn, stepsOf(m, at)...)
			}
			if t != "" {
				l := chatLine{who: "a", text: full(raw), t: at, steps: append([]step(nil), turn...)}
				if turnT > 0 {
					l.took = at - turnT
				}
				chat = append(chat, l)
				locked = false
			}
			if types["tool_use"] && len(chat) > 0 && !locked {
				n := chat[len(chat)-1]
				note, chat, locked = &n, chat[:len(chat)-1], true
			}
		} else if !types["tool_result"] {
			locked = true // the turn ended: what Claude said last in it is its answer
			if realUser(t) && !strings.Contains(t, "[whatnow]") {
				said(runes(full(raw), 2000))
			}
			if typed(t) { // also a short "ok", and a message from the dashboard: a new turn begins
				turn, turnT = nil, at
			}
		}
	}
	if note != nil && (len(chat) == 0 || note.t >= chat[len(chat)-1].t) {
		chat = append(chat, *note)
	}
	if len(chat) > 80 {
		chat = chat[len(chat)-80:]
	}
	info.First, info.LastU, info.LastA, info.Chat = runes(info.First, 140), runes(info.LastU, 160), runes(info.LastA, 200), chat
	info.Turn, info.TurnT = turn, turnT
	tcacheMu.Lock()
	tcache[sid] = cacheItem{path, mtime, size, info}
	tcacheMu.Unlock()
	return info
}

var _ = json.Number("") // parsed transcripts keep numbers as json.Number

// ctxWindow is the size of the context window of a model, as Claude Code documents it: 1M tokens for the Fable
// models, Opus 4.7 and later, Sonnet 5 and later and Haiku 5.5; "[1m]" asks for it on the others; 200K otherwise.
// A context already larger than 200K is in a 1M window whatever the name says.
func ctxWindow(model string, used int64) int64 {
	m := strings.ToLower(model)
	big := strings.Contains(m, "[1m]") || strings.Contains(m, "fable") || strings.Contains(m, "haiku-5-5")
	for _, f := range []string{"opus", "sonnet"} {
		if i := strings.Index(m, "claude-"+f+"-"); i >= 0 {
			var maj, min int
			fmt.Sscanf(strings.ReplaceAll(m[i+len("claude-"+f+"-"):], "-", " "), "%d %d", &maj, &min)
			big = big || maj >= 5 || (f == "opus" && maj == 4 && min >= 7)
		}
	}
	if big || used > 200_000 {
		return 1_000_000
	}
	return 200_000
}
