package factory

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"rigroll/internal/offered"
	"rigroll/internal/pirun"
	"rigroll/internal/store"
)

// The owner's own Pi extensions (offered.Own). He switches one on for one
// member on its Tools and skills page; that member's Pi then gets its files
// with -e. A member with a fixed list of tools needs their names in --tools,
// so before a start a short Pi with no session loads them and says which
// tools they bring. That also finds the one that does not load: Pi ends over
// it.

// OwnRow is the row of one of the owner's extensions on a member's page.
type OwnRow struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	From  string   `json:"from"`
	On    bool     `json:"on"`
	Fault string   `json:"fault,omitempty"` // what is wrong, in plain words
	Tools []string `json:"tools"`           // as of the member's last start; null before the first
}

// ownLoad is what a member's next Pi loads of them.
type ownLoad struct {
	exts  []offered.OwnExt
	tools []string
}

// add gives Pi's arguments the extensions, last, and their tools to an
// allowlist, or Pi would hide them.
func (o ownLoad) add(args []string) []string {
	if i := slices.Index(args, "--tools"); i >= 0 && len(o.tools) > 0 {
		args[i+1] = strings.Join(append([]string{args[i+1]}, o.tools...), ",")
	}
	for _, e := range o.exts {
		for _, file := range e.Files {
			args = append(args, "-e", file)
		}
	}
	return args
}

// env adds ownEnv where some are loaded.
func (o ownLoad) env(env []string) []string {
	if len(o.exts) == 0 {
		return env
	}
	return append(env, ownEnv...)
}

// ownEnv is what a Pi with some of them gets: rig-roll's tools then keep its
// session from being replaced, and pi-toolkit's own compaction stays off.
var ownEnv = []string{"RIGROLL_OWN_EXTENSIONS=1", "OPS_BUDGET_DISABLED=1"}

// ownProbes keeps what a probe found, until a file of the set changes or an
// extension is switched on or off.
// shortcut: only the entry files are looked at; a change deeper in a package
// is seen after it is switched off and on.
type ownProbes struct {
	mu   sync.Mutex
	seen map[string]ownProbed
}

type ownProbed struct{ tools, faults map[string][]string }

type probedTool struct{ Name, Path string }

// ownProbeMost is the longest a probe waits for the extensions to start.
var ownProbeMost = 30 * time.Second

const probeMark = "rigroll-probe:"

// probeExtension is loaded last, so the others have started when it reports.
const probeExtension = `export default function (pi: any) {
	pi.on("session_start", async (_event: any, ctx: any) => {
		const tools = pi.getAllTools().map((t: any) => ({ name: t.name, path: t.sourceInfo?.path ?? "" }));
		ctx.ui.notify("` + probeMark + `" + JSON.stringify(tools), "info");
	});
}
`

// Pi's own tools: an extension that wraps one does not give it to a member
// whose list leaves it out.
var piTools = []string{"read", "bash", "edit", "write", "grep", "find", "ls"}

// ownRows are the rows of a role's page. Call with f.mu held.
func (f *Factory) ownRows(role string) []OwnRow {
	if !f.opt.TeamTools {
		return nil
	}
	ms := f.st.Members[role]
	if ms == nil {
		ms = &MemberState{}
	}
	var out []OwnRow
	found := offered.Own(ownerPiDir())
	for _, e := range found {
		row := OwnRow{ID: e.ID, Name: e.Name, From: e.From, On: slices.Contains(ms.Extensions, e.ID), Fault: ms.ExtFault[e.ID]}
		if tools, started := ms.ExtTools[e.ID]; row.On && started {
			row.Tools = append([]string{}, tools...)
		}
		out = append(out, row)
	}
	for _, id := range ms.Extensions {
		if !slices.ContainsFunc(found, func(e offered.OwnExt) bool { return e.ID == id }) {
			name := strings.TrimSuffix(strings.TrimSuffix(filepath.Base(strings.TrimPrefix(id, "npm:")), ".ts"), ".js")
			out = append(out, OwnRow{ID: id, Name: name, From: id, On: true,
				Fault: "Not on this computer; " + f.memberName(role) + " works without it."})
		}
	}
	return out
}

// loadOwn is what the member's next Pi loads: the extensions switched on for
// it that are here and start. args and env are that Pi's, without them.
func (f *Factory) loadOwn(m *Member, dir string, args, env []string) ownLoad {
	var load ownLoad
	f.mu.Lock()
	var on []string
	if ms := m.state(); ms != nil {
		on = slices.Clone(ms.Extensions)
	}
	f.mu.Unlock()
	if !f.opt.TeamTools || m.aside || len(on) == 0 {
		return load
	}
	var exts []offered.OwnExt
	for _, e := range offered.Own(ownerPiDir()) {
		if slices.Contains(on, e.ID) {
			exts = append(exts, e)
		}
	}
	if len(exts) == 0 {
		return load
	}
	// The probe gets rig-roll's Pi folder and our own extensions too.
	var base []string
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--agent-dir" || args[i] == "-e" {
			base = append(base, args[i], args[i+1])
			i++
		}
	}
	res := f.probeOwn(dir, base, slices.Concat(env, ownEnv), exts)
	var said []string
	f.mu.Lock()
	ms := m.state()
	if ms.ExtTools == nil {
		ms.ExtTools = map[string][]string{}
	}
	for _, e := range exts {
		if why := res.faults[e.ID]; why != nil {
			ms.setFault(e.ID, why[0])
			said = append(said, e.Name+": "+why[0])
			continue
		}
		delete(ms.ExtFault, e.ID)
		ms.ExtTools[e.ID] = append([]string{}, res.tools[e.ID]...)
		load.exts = append(load.exts, e)
		load.tools = append(load.tools, res.tools[e.ID]...)
	}
	f.saveState()
	f.mu.Unlock()
	for _, s := range said {
		f.emit(Event{Kind: "error", Member: m.Name, Copy: m.Copy, Text: s + " The work goes on without it."})
	}
	f.emitMember(m)
	return load
}

func (ms *MemberState) setFault(id, why string) {
	if ms.ExtFault == nil {
		ms.ExtFault = map[string]string{}
	}
	ms.ExtFault[id] = why
}

// probeOwn starts Pi with the extensions until it starts, leaving out each
// time those it names on stderr, or all when it names none.
func (f *Factory) probeOwn(dir string, base, env []string, exts []offered.OwnExt) ownProbed {
	key := strings.Join(base, "\n")
	for _, e := range exts {
		for _, file := range e.Files {
			if st, err := os.Stat(file); err == nil {
				key += fmt.Sprintf("\n%s %d %d", file, st.Size(), st.ModTime().UnixNano())
			}
		}
	}
	f.own.mu.Lock()
	res, ok := f.own.seen[key]
	f.own.mu.Unlock()
	if ok {
		return res
	}
	res = ownProbed{tools: map[string][]string{}, faults: map[string][]string{}}
	probe := filepath.Join(f.dir, "run", "own-probe.ts")
	if err := store.WriteFile(probe, []byte(probeExtension)); err != nil {
		for _, e := range exts {
			res.faults[e.ID] = []string{"It was not loaded: " + err.Error()}
		}
		return res
	}
	// The probe is not the member: it must not reach the hub in its name.
	env = append(slices.Clone(env), "RIGROLL_URL=", "RIGROLL_TOKEN=")
	for left := exts; len(left) > 0; {
		args := append([]string{"--no-session", "--no-skills"}, base...)
		args = append(ownLoad{exts: left}.add(args), "-e", probe)
		tools, stderr, err := f.runProbe(dir, args, env)
		if errors.Is(err, errClosed) {
			return res
		}
		if err == nil {
			for _, t := range tools {
				if e := ownerOfFile(left, t.Path); e != "" && !slices.Contains(piTools, t.Name) {
					res.tools[e] = append(res.tools[e], t.Name)
				}
			}
			break
		}
		bad := ownNamed(left, stderr)
		if len(bad) == 0 {
			bad = left
		}
		for _, e := range bad {
			why := "It did not load: " + err.Error()
			if line := ownLine(e, stderr); line != "" {
				why = "It did not load. Pi said: " + line
			}
			res.faults[e.ID] = []string{why}
		}
		left = slices.DeleteFunc(slices.Clone(left), func(e offered.OwnExt) bool { return res.faults[e.ID] != nil })
	}
	f.own.mu.Lock()
	if f.own.seen == nil {
		f.own.seen = map[string]ownProbed{}
	}
	f.own.seen[key] = res
	f.own.mu.Unlock()
	return res
}

// runProbe runs one probe: the tools it reports, or what it wrote on stderr
// and why it did not report.
func (f *Factory) runProbe(dir string, args, env []string) ([]probedTool, string, error) {
	got := make(chan []probedTool, 1)
	var stderr bytes.Buffer
	p, err := pirun.Start(pirun.Config{Args: args, Dir: dir, Env: env, Stderr: &stderr}, func(e pirun.Event) {
		var x struct{ Method, Message string }
		if e.Type != "extension_ui_request" || e.Decode(&x) != nil || x.Method != "notify" {
			return
		}
		if raw, ok := strings.CutPrefix(x.Message, probeMark); ok {
			var tools []probedTool
			if json.Unmarshal([]byte(raw), &tools) == nil {
				select {
				case got <- tools:
				default:
				}
			}
		}
	})
	if err != nil {
		return nil, "", err
	}
	var tools []probedTool
	select {
	case tools = <-got:
	case <-p.Done():
		err = errors.New("Pi ended as it started.")
	case <-time.After(ownProbeMost):
		err = fmt.Errorf("Pi did not start within %d seconds with it.", int(ownProbeMost.Seconds()))
	case <-f.closed:
		err = errClosed
	}
	p.Stop(2 * time.Second) // stderr is complete once it has ended
	if tools == nil {
		select {
		case tools = <-got: // it reported and ended
			err = nil
		default:
		}
	}
	return tools, stderr.String(), err
}

// paths are the ways a program may name a file: as given and with its links
// followed.
func paths(p string) []string {
	if real, err := filepath.EvalSymlinks(p); err == nil && real != p {
		return []string{p, real}
	}
	return []string{p}
}

// ownerOfFile is the extension that has the file, or "".
func ownerOfFile(exts []offered.OwnExt, file string) string {
	for _, e := range exts {
		for _, have := range e.Files {
			for _, p := range paths(have) {
				if slices.Contains(paths(file), p) {
					return e.ID
				}
			}
		}
	}
	return ""
}

// ownLine is the first line of said that names the extension, or "".
func ownLine(e offered.OwnExt, said string) string {
	var names []string
	for _, p := range paths(e.Root) {
		names = append(names, p+string(filepath.Separator), p+`"`, p+":")
	}
	for _, file := range e.Files {
		names = append(names, paths(file)...)
	}
	for line := range strings.SplitSeq(said, "\n") {
		if slices.ContainsFunc(names, func(n string) bool { return strings.Contains(line, n) }) {
			return ClipRunes(strings.TrimSpace(line), 300)
		}
	}
	return ""
}

func ownNamed(exts []offered.OwnExt, said string) []offered.OwnExt {
	var out []offered.OwnExt
	for _, e := range exts {
		if ownLine(e, said) != "" {
			out = append(out, e)
		}
	}
	return out
}

// ownFailed marks extensions the member's Pi did not start with, though the
// probe did: they stay on and are tried again at the next start.
func (f *Factory) ownFailed(m *Member, exts []offered.OwnExt, said string) {
	f.mu.Lock()
	for _, e := range exts {
		why := "It did not load."
		if line := ownLine(e, said); line != "" {
			why = "It did not load. Pi said: " + line
		}
		m.state().setFault(e.ID, why)
	}
	f.saveState()
	f.mu.Unlock()
	f.emit(Event{Kind: "error", Member: m.Name, Copy: m.Copy, Text: "Pi did not start with the extensions of your own; the work goes on without them."})
	f.emitMember(m)
}

// ownLoaded are the extensions of the member's running Pi.
func (m *Member) ownLoaded() []offered.OwnExt {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.own
}

// switchOwnOff takes extensions that broke away from the member's role; why
// stays on their rows until the owner switches them on again.
func (f *Factory) switchOwnOff(m *Member, exts []offered.OwnExt, why string) {
	var names []string
	f.mu.Lock()
	ms := m.state()
	for _, e := range exts {
		ms.Extensions = without(ms.Extensions, e.ID)
		ms.setFault(e.ID, why)
		names = append(names, e.Name)
	}
	f.saveState()
	f.restartIdle(m.Name)
	f.mu.Unlock()
	f.emit(Event{Kind: "error", Member: m.Name, Copy: m.Copy, Text: strings.Join(names, ", ") + ": " + why})
	f.emitMember(m)
	f.changed()
}

// ownError notes an extension_error of one of the member's extensions.
func (m *Member) ownError(file, said string) {
	exts := m.ownLoaded()
	id := ownerOfFile(exts, file)
	if id == "" {
		return
	}
	m.f.mu.Lock()
	m.state().setFault(id, "It failed while running: "+ClipRunes(firstLine(said), 300))
	m.f.saveState()
	m.f.mu.Unlock()
	m.f.emitMember(m)
}

// ownCrashed switches off what a Pi that ended by itself named on stderr.
func (m *Member) ownCrashed(stderr string) {
	if bad := ownNamed(m.ownLoaded(), stderr); len(bad) > 0 {
		m.f.switchOwnOff(m, bad, "Switched off for "+m.DisplayName()+": its Pi ended unexpectedly and named this extension.")
	}
}

// ownGoOn is what a member is asked when an extension cut its turn off.
const ownGoOn = "Your last turn was cut off by an extension that is now switched off. Go on where you left off."

// ownCompacted answers a summary rig-roll did not ask for (Pi calls it
// manual): an extension did it, and rig-roll cannot tell which. Pi cuts the
// turn off first, so a turn rig-roll does not wait for is asked again here
// (askLocked does the others).
func (m *Member) ownCompacted() {
	m.mu.Lock()
	exts, ours := m.own, m.compacting
	if ours || len(exts) == 0 {
		m.mu.Unlock()
		return
	}
	m.shortened = true
	again := !m.asking && m.aborted && time.Since(m.turnEnd) < 5*time.Second
	replyTo, stops := m.lastReplyTo, m.sentStops // a Stop of the cut turn holds
	m.mu.Unlock()
	name := m.DisplayName() // under f.mu, which is taken before m.mu
	why := "Switched off for " + name + ": it shortened the session by itself, which rig-roll does itself."
	if len(exts) > 1 {
		why = "Switched off for " + name + ": one of its extensions shortened the session by itself, and rig-roll cannot tell which."
	}
	m.f.switchOwnOff(m, exts, why)
	if again {
		go m.sayAgain(ownGoOn, replyTo, stops)
	}
}

// sayAgain gives the member a message again after its turn was cut or refused.
// Not sayWith: the message before this one may still be on its way, and
// waiting for it is not the handover note sayWith would name.
func (m *Member) sayAgain(text, replyTo string, stops int) {
	m.idleMu.Lock()
	defer m.idleMu.Unlock()
	if err := m.sayLocked(text, replyTo, nil, stops); err != nil {
		m.f.emit(Event{Kind: "error", Member: m.Name, Copy: m.Copy, Text: "The message could not be given again: " + err.Error()})
	}
}

// cutByExtension says, once, that the turn that was just aborted was cut off
// by an extension's summary. Pi reports that right after the turn's end.
func (m *Member) cutByExtension() bool {
	for i := 0; i < 20 && len(m.ownLoaded()) > 0; i++ {
		m.mu.Lock()
		cut := m.shortened
		m.shortened = false
		m.mu.Unlock()
		if cut {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

// checkOwn refuses to switch on what is not on this computer. Call with f.mu
// held.
func checkOwn(on, want []string) error {
	found := offered.Own(ownerPiDir())
	for _, id := range want {
		if !slices.Contains(on, id) && !slices.ContainsFunc(found, func(e offered.OwnExt) bool { return e.ID == id }) {
			return fmt.Errorf("%q is not a Pi extension on this computer.", id)
		}
	}
	return nil
}

// setOwn takes the page's list of what is on. Call with f.mu held.
func (f *Factory) setOwn(role string, ms *MemberState, want []string) {
	for _, id := range want {
		if !slices.Contains(ms.Extensions, id) {
			delete(ms.ExtFault, id)
		}
	}
	ms.Extensions = slices.Clone(want)
	f.own.mu.Lock()
	f.own.seen = nil // switching off and on looks again
	f.own.mu.Unlock()
	f.restartIdle(role)
}

// splitOff takes the ext:<id> entries out of a toolsOff list: they switch an
// extension off and are not kept. only says the list held nothing else, so
// the rest of what is off stays.
func splitOff(toolsOff []string) (rest, ids []string, only bool) {
	rest = []string{}
	for _, t := range toolsOff {
		if id, ok := strings.CutPrefix(t, "ext:"); ok {
			ids = append(ids, id)
		} else {
			rest = append(rest, t)
		}
	}
	return rest, ids, len(ids) > 0 && len(rest) == 0
}
