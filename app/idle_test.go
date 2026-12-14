package main

import (
	"testing"
	"time"
)

// Who looks at a session, and what keeps the terminal of one opened in a terminal.
func TestTheLifeOfASessionProcess(t *testing.T) {
	procCmd.mu.Lock()
	procCmd.cmd = map[int]string{
		100: "/Users/x/.local/share/herdr-core/active/Herdr Core.app/Contents/MacOS/herdr-core hold --socket x",
		101: "/bin/zsh -l",
		102: "claude",
		200: "/bin/zsh -l",
		201: "claude",
		300: "claude bg-spare --bg-spare /tmp/x.sock",
		400: "/Users/x/.local/bin/claude attach 3333aaaa",
	}
	procCmd.ppid = map[int]int{101: 100, 102: 101, 201: 200, 300: 1, 400: 1}
	procCmd.at = time.Now()
	procCmd.mu.Unlock()
	t.Cleanup(func() { procCmd.mu.Lock(); procCmd.at = time.Time{}; procCmd.mu.Unlock() })

	w, h := lifeOf(map[string]any{"pid": 102, "kind": "interactive", "sessionId": "1111aaaa-x"})
	eq(t, h, "herdr", "kept by Herdr")
	eq(t, w, false)
	_, h = lifeOf(map[string]any{"pid": 201, "kind": "interactive", "sessionId": "2222aaaa-x"})
	eq(t, h, "", "in an ordinary terminal")
	w, _ = lifeOf(map[string]any{"pid": 300, "kind": "background", "id": "3333aaaa"})
	eq(t, w, true, "a claude attach of it runs")
	w, _ = lifeOf(map[string]any{"pid": 300, "kind": "background", "id": "4444aaaa"})
	eq(t, w, false, "nobody looks")
}

// Sleep stops the process of a session and keeps the session: a background one through claude stop, one opened in
// a terminal by SIGTERM; a working one is not stopped.
func TestSleepStopsTheProcessOfASession(t *testing.T) {
	e := withDemo(t)
	var stopped []string
	var termed []int
	s0, p0 := stopBackground, signalProc
	stopBackground = func(id string) error { stopped = append(stopped, id); return nil }
	signalProc = func(pid int) error { termed = append(termed, pid); return nil }
	t.Cleanup(func() { stopBackground, signalProc = s0, p0 })
	e.setAgents(map[string]map[string]any{
		"11111111-bbbb": {"id": "11111111", "kind": "background", "status": "idle", "pid": 300, "cwd": e.home},
		"22222222-bbbb": {"kind": "interactive", "status": "idle", "pid": 102, "cwd": e.home},
		"33333333-bbbb": {"id": "33333333", "kind": "background", "status": "busy", "pid": 301, "cwd": e.home},
	})
	code, r := act2(t, map[string]any{"action": "sleep", "session": "11111111-bbbb"})
	eq(t, code, 200, r)
	eqList(t, stopped, []string{"11111111"}, "claude stop")
	code, r = act2(t, map[string]any{"action": "sleep", "session": "22222222-bbbb"})
	eq(t, code, 200, r)
	eq(t, len(termed), 1, "SIGTERM")
	eq(t, termed[0], 102)
	code, _ = act2(t, map[string]any{"action": "sleep", "session": "33333333-bbbb"})
	eq(t, code, 409, "a working session is not stopped")
	code, r = act2(t, map[string]any{"action": "sleep", "session": "99999999-bbbb"})
	eq(t, code, 200, r)
	eq(t, r["already"], any(true), "no process: it sleeps already")
	code, _ = act2(t, map[string]any{"action": "sleep", "session": "../x"})
	eq(t, code, 400)
}
