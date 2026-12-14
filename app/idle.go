package main

// Sessions nobody uses any more still take memory: a session opened in a terminal whose window was closed while a
// program (Herdr, tmux, screen) kept its terminal alive, a background session nobody looks at, a "claude attach"
// left behind. The Sessions list says which ones hang, and "Sleep" stops the process of one: the session itself,
// its conversation and its id, stays, and a message from the dashboard or Connect continues it (claude --resume).
//
// Nothing is put to sleep by itself: only the user's button does it.

import (
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const hangAfter = 2 * time.Hour // silent this long, with nobody looking: it hangs

var holders = []string{"herdr", "tmux", "screen", "zellij", "abduco", "dtach"}

var procCmd struct {
	mu   sync.Mutex
	at   time.Time
	cmd  map[int]string
	ppid map[int]int
}

// commands is the command line and the parent of every process, read at most every 5 seconds.
func commands() (map[int]string, map[int]int) {
	procCmd.mu.Lock()
	defer procCmd.mu.Unlock()
	if time.Since(procCmd.at) < 5*time.Second && procCmd.cmd != nil {
		return procCmd.cmd, procCmd.ppid
	}
	cmd, ppid := map[int]string{}, map[int]int{}
	if runtime.GOOS != "windows" {
		if out, err := exec.Command("ps", "-axo", "pid=,ppid=,command=").Output(); err == nil {
			for _, line := range strings.Split(string(out), "\n") {
				f := strings.Fields(line)
				if len(f) < 3 {
					continue
				}
				p, e1 := strconv.Atoi(f[0])
				pp, e2 := strconv.Atoi(f[1])
				if e1 == nil && e2 == nil {
					cmd[p], ppid[p] = strings.Join(f[2:], " "), pp
				}
			}
		}
	}
	procCmd.cmd, procCmd.ppid, procCmd.at = cmd, ppid, time.Now()
	return cmd, ppid
}

// lifeOf says, for a session with a process, who looks at it: "attach" when a `claude attach` of it runs (the
// window of the dashboard, or another terminal), and for one opened in a terminal, the program that keeps that
// terminal ("herdr", "tmux"...) when there is one: its window may be closed while the session goes on.
func lifeOf(a map[string]any) (watched bool, held string) {
	pid := int(num(a["pid"]))
	cmd, ppid := commands()
	short := str(a, "id")
	if sid := str(a, "sessionId"); short == "" && len(sid) >= 8 {
		short = sid[:8]
	}
	if short != "" {
		for _, c := range cmd {
			if i := strings.Index(c, " attach "); i >= 0 && strings.Contains(c, "claude") && strings.HasPrefix(strings.TrimSpace(c[i+8:]), short) {
				watched = true
				break
			}
		}
	}
	if str(a, "kind") != "background" && pid > 0 {
		for p, n := ppid[pid], 0; p > 1 && n < 12; p, n = ppid[p], n+1 {
			low := strings.ToLower(cmd[p])
			for _, h := range holders {
				if strings.Contains(low, "/"+h) || strings.HasPrefix(low, h) {
					return watched, h
				}
			}
		}
	}
	return watched, ""
}

// sleepSession stops the process of a session that hangs; the session stays and can be continued. A background
// session is stopped by Claude Code (claude stop); one opened in a terminal gets SIGTERM, as when its terminal
// closes. A session that is working is not stopped: its turn would be cut.
func sleepSession(sid string) (int, any) {
	if !sidRe.MatchString(sid) {
		return 400, map[string]any{"error": "bad session"}
	}
	a := activeSessions()[sid]
	if a == nil {
		return 200, map[string]any{"ok": true, "already": true} // no process: it sleeps already
	}
	if str(a, "status") == "busy" {
		return 409, map[string]any{"error": "the session is working now: it is not put to sleep in the middle of its turn"}
	}
	if str(a, "kind") == "background" {
		id := str(a, "id")
		if id == "" {
			id = sid
		}
		if err := stopBackground(id); err != nil {
			return 500, map[string]any{"error": "Claude Code did not stop the session: " + err.Error()}
		}
	} else {
		pid := int(num(a["pid"]))
		if pid <= 1 || runtime.GOOS == "windows" {
			return 500, map[string]any{"error": "the process of this session is not known"}
		}
		if err := signalProc(pid); err != nil {
			return 500, map[string]any{"error": "could not stop the process: " + err.Error()}
		}
	}
	agentsReset()
	return 200, map[string]any{"ok": true}
}

// signalProc ends a process as a closing terminal does (SIGTERM; see proc_unix.go); the tests replace it.
var signalProc = termProc
