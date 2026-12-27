package factory

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// leadStood says what a Lead's turn that does not end waits for: the answer
// to its prompt or the end of the turn, what rig-roll read of them from Pi,
// and where the goroutines that bring them stand (T-405). Call with f.mu
// held; it waits for no lock.
func leadStood(b *strings.Builder, f *Factory) {
	if !slices.ContainsFunc(f.st.LeadQueue, func(t *leadTurn) bool { return t.Running }) {
		return
	}
	m := f.member(f.def.Foreman)
	if m == nil {
		return
	}
	if m.mu.TryLock() {
		fmt.Fprintf(b, "  Lead busy=%t status=%q has a Pi=%t unread steers=%d\n", m.busy, m.status, m.proc != nil, len(m.steered))
		m.mu.Unlock()
	} else {
		b.WriteString("  Lead: its mu is held\n")
	}
	for name, l := range map[string]interface {
		TryLock() bool
		Unlock()
	}{"askMu": &m.askMu, "sendMu": &m.sendMu, "statsMu": &m.statsMu} {
		if l.TryLock() {
			l.Unlock()
		} else {
			fmt.Fprintf(b, "  Lead %s is held\n", name)
		}
	}

	// The last prompt the stand-in Pi got from the Lead, and what rig-roll
	// read from it since. The raw log holds every record but streamed pieces.
	id := ""
	sent, _ := os.ReadFile(os.Getenv("FAKEPI_LOG"))
	for line := range strings.SplitSeq(string(sent), "\n") {
		sess, cmd, _ := strings.Cut(line, " ")
		var c struct{ ID, Type string }
		if strings.Contains(sess+"-", "-"+m.Copy+"-") && json.Unmarshal([]byte(cmd), &c) == nil && c.Type == "prompt" {
			id = c.ID
		}
	}
	var raw []string
	logs, _ := filepath.Glob(filepath.Join(agentLogs(f.dir), m.Copy+"-*.jsonl"))
	for _, p := range logs { // by day, so in order
		r, _ := os.ReadFile(p)
		raw = append(raw, strings.Split(strings.TrimSpace(string(r)), "\n")...)
	}
	answered, settled := false, false
	for _, line := range raw {
		var r struct{ ID, Type, Command string }
		json.Unmarshal([]byte(line), &r)
		switch {
		case r.Type == "response" && r.Command == "prompt" && r.ID == id:
			answered, settled = true, false
		case r.Type == "agent_settled" && answered:
			settled = true
		}
	}
	fmt.Fprintf(b, "  Lead prompt %s: rig-roll read Pi's answer to it: %t; then the end of the turn (agent_settled): %t\n", id, answered, settled)
	b.WriteString("  what rig-roll read from the Lead's Pi, last lines:\n")
	for _, l := range raw[max(0, len(raw)-12):] {
		fmt.Fprintf(b, "    %s\n", ClipLine(l, 200))
	}

	s := make([]byte, 1<<20)
	b.WriteString("  the goroutines of the Lead's turn and of the Pis' readers (a reader in IO wait has handled all its Pi sent):\n")
	for g := range strings.SplitSeq(string(s[:runtime.Stack(s, true)]), "\n\n") {
		if !strings.Contains(g, ").askLocked(") && !strings.Contains(g, ").leadLoop(") && !strings.Contains(g, "pirun.(*Proc).read(") {
			continue
		}
		// Its state, and of its frames rig-roll's own: function and line.
		lines := strings.Split(g, "\n")
		fmt.Fprintf(b, "    %s\n", lines[0])
		for i, l := range lines[:len(lines)-1] {
			if strings.HasPrefix(l, "rigroll/") {
				fn, _, _ := strings.Cut(l, "(0x")
				at, _, _ := strings.Cut(filepath.Base(lines[i+1]), " ")
				fmt.Fprintf(b, "      %s %s\n", fn, at)
			}
		}
	}
}
