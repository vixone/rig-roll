package factory

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// noteTeam is a running team with its fake Pi's log. turn has a member take
// one turn in its own chat and says whether its Pi started again for it, and
// the prompt it runs on. A Pi writes its prompt file at each start and never
// after, so a file that is back after it was removed is one start.
type noteTeam struct {
	*Factory
	t       *testing.T
	log     string
	turns   int
	prompts map[string]string
}

func openNoteTeam(t *testing.T, workers ...string) *noteTeam {
	t.Helper()
	log := pitest.Use(t)
	f := openTeam(t, project(t, buildReview, append(workers, "reviewer:review")...))
	t.Cleanup(f.Close)
	return &noteTeam{Factory: f, t: t, log: log, prompts: map[string]string{}}
}

func (n *noteTeam) turn(member string) (restarted bool, prompt string) {
	n.t.Helper()
	n.turns++
	text := fmt.Sprintf("Turn number %d.", n.turns)
	if _, err := n.SayWith(member, text, "", nil, false); err != nil {
		n.t.Fatal(err)
	}
	waitFor(n.t, member+"'s turn", func() bool { return len(sentTo(n.t, n.log, text)) == 1 && !n.Member(member).Busy() })
	p := filepath.Join(n.dir, "run", n.Member(member).Copy+".prompt.md")
	if b, err := os.ReadFile(p); err == nil {
		restarted, n.prompts[member] = true, string(b)
		os.Remove(p)
	}
	return restarted, n.prompts[member]
}

// after has the member take a turn after do, and checks whether that
// restarted its Pi.
func (n *noteTeam) after(what, member string, want bool, do func() error) string {
	n.t.Helper()
	if err := do(); err != nil {
		n.t.Fatalf("%s: %v", what, err)
	}
	got, prompt := n.turn(member)
	if got != want {
		n.t.Fatalf("%s: restarted %v, want %v", what, got, want)
	}
	return prompt
}

// endTask ends a task as merged, and with it the notes that waited for it.
func (n *noteTeam) endTask(id string) error {
	n.mu.Lock()
	n.items[id].Ended = EndMerged
	n.mu.Unlock()
	n.notesEnded(id)
	return nil
}

// scale has the Lead fix a role at a number of copies and waits for them.
func (n *noteTeam) scale(role string, copies int) {
	n.t.Helper()
	if _, err := n.ScaleRole("lead", role, &copies, "the test asks"); err != nil {
		n.t.Fatal(err)
	}
	waitFor(n.t, role+"'s copies", func() bool { return len(roleInfo(n.t, n.Factory, role).Copies) == copies })
}

func (n *noteTeam) task(title string) string {
	n.t.Helper()
	if _, err := n.CreateTaskIn("lead", title, "Some work for later.", "", "backlog"); err != nil {
		n.t.Fatal(err)
	}
	for _, s := range n.Items() {
		if s.Title == title {
			return s.ID
		}
	}
	n.t.Fatalf("no task %q", title)
	return ""
}

// A member's own notes, and one that ends with its merged task, restart no
// Pi. A fresh session's prompt has none of them either.
func TestAMembersOwnNoteRestartsNoPi(t *testing.T) {
	for _, member := range []string{"lead", "builder"} {
		t.Run(member, func(t *testing.T) {
			n := openNoteTeam(t, "builder:implement")
			task := n.task("Add a thing")
			n.turn(member)
			own := func(text, until string) func() error {
				return func() error { _, err := n.AddNoteWith(member, text, until); return err }
			}
			n.after("a new note", member, false, own("Run make first.", ""))
			n.after("a second note", member, false, own("The old path.", ""))
			n.after("a note with an end", member, false, own("Skip the slow test.", task))
			n.after("a removed note", member, false, func() error { return n.RemoveOwnNote(member, "N-2") })
			n.after("a merged task", member, false, func() error { return n.endTask(task) })
			p := n.after("a fresh session", member, true, func() error {
				// A turn lets go of its member a moment after it ends: asked
				// before that, the fresh start is only noted for later.
				settled(t, n.Factory, member)
				return n.Member(member).Fresh("the test asks")
			})
			for text, want := range map[string]bool{"Run make first.": false, "The old path.": false, "Skip the slow test.": false, "## Your notes": false} {
				if strings.Contains(p, text) != want {
					t.Errorf("the fresh prompt has %q: %v, want %v", text, !want, want)
				}
			}
		})
	}
}

// A rule is in the member's prompt at its next request, and no other
// member's Pi starts again for it. A note from others is not in the prompt,
// so it restarts no Pi.
func TestOnlyARuleFromOthersRestartsAPi(t *testing.T) {
	n := openNoteTeam(t, "builder:implement")
	n.turn("lead")
	n.turn("builder")
	has := func(p, text string, want bool) {
		t.Helper()
		if strings.Contains(p, text) != want {
			t.Fatalf("the prompt has %q: %v, want %v", text, !want, want)
		}
	}
	has(n.after("a rule", "builder", true, func() error { return n.AddRule("builder", "Never push.") }), "## Rules\n\n- Never push.\n", true)
	n.after("the Builder's rule", "lead", false, func() error { return nil })
	n.after("the same rule again", "builder", false, func() error { return n.AddRule("builder", "Never push.") })
	n.after("the Lead's Rules box", "lead", true, func() error { return n.SetPromptSections("lead", map[string]string{"rules": "- Ask first."}) })
	n.after("the Lead's rule", "builder", false, func() error { return nil })
	has(n.after("a note from others", "builder", false, func() error { _, err := n.AddNote("builder", "Use make."); return err }), "Use make.", false)
	n.after("no change", "builder", false, func() error { return nil })
	n.after("a note removed by others", "builder", false, func() error { return n.RemoveNote("builder", "N-1") })
	has(n.after("a rule removed", "builder", true, func() error { return n.SetPromptSections("builder", map[string]string{"rules": ""}) }), "Never push.", false)
}

// The prompt names the bounds, so a copy that starts or stops changes
// nothing in it.
func TestACopyStartingOrStoppingLeavesThePromptsAsTheyAre(t *testing.T) {
	n := openNoteTeam(t, "builder:implement:1:3")
	all := func() string {
		n.mu.Lock()
		defer n.mu.Unlock()
		out := ""
		for _, r := range n.roles {
			out += n.composePrompt(r.copies[0], n.work)
		}
		return out
	}
	before := all()
	if !strings.Contains(before, "worker builder, implement, lowest 1, highest 3\n") || !strings.Contains(before, "worker reviewer, review, lowest 1, highest 1\n") {
		t.Fatalf("no bounds in:\n%s", before)
	}
	n.scale("builder", 2)
	if all() != before {
		t.Fatal("a copy that started changed a prompt")
	}
	n.scale("builder", 1)
	if all() != before {
		t.Fatal("a copy that stopped changed a prompt")
	}
	// Past a highest of 1, a second copy still knows its own name.
	n.mu.Lock()
	defer n.mu.Unlock()
	first := n.composePrompt(n.member("reviewer"), n.work)
	second := n.addCopy(n.role("reviewer"))
	if p := n.composePrompt(second, n.work); !strings.Contains(p, "You are Reviewer-2, a copy of Reviewer,") {
		t.Fatalf("the second copy's prompt:\n%s", ClipRunes(p, 400))
	}
	if n.composePrompt(n.member("reviewer"), n.work) != first {
		t.Fatal("a second copy changed the first one's prompt")
	}
}

// Prompt sections, tools and skills restart the Pi, as before. Auto mode
// restarts none: its words are in the prompt from the next start on.
func TestOtherPromptChangesApplyAsBefore(t *testing.T) {
	n := openNoteTeam(t, "builder:implement")
	n.turn("builder")
	patch := func(p MemberPatch) func() error { return func() error { return n.PatchMember("builder", p) } }
	if p := n.after("a section", "builder", true, patch(MemberPatch{Sections: map[string]string{"facts": "It is written in Go."}})); !strings.Contains(p, "It is written in Go.") {
		t.Fatal("the new section is not in the prompt")
	}
	n.after("a tool", "builder", true, patch(MemberPatch{ToolsOff: &[]string{"bash"}}))
	n.after("a skill", "builder", true, patch(MemberPatch{ToolsOff: &[]string{"bash", "skill:tidy"}}))
	n.after("auto mode", "builder", false, func() error { return n.PatchConfig(ConfigPatch{Auto: ptr(true)}) })
	if p := n.after("the next start", "builder", true, patch(MemberPatch{ToolsOff: &[]string{}})); !strings.Contains(p, "Auto mode is on") {
		t.Fatal("auto mode is not in the prompt after the next start")
	}
}

// One Lead session as in retro 1: the Lead keeps and drops notes, tasks are
// merged, copies come and go. Before T-166 the prompt went out again 6 times
// here; now only the owner's rule sends it.
func TestALeadSessionIsSentItsPromptAgainOnlyForARule(t *testing.T) {
	n := openNoteTeam(t, "builder:implement:1:2")
	task := n.task("Add a thing")
	_, last := n.turn("lead")
	session := n.Member("lead").sess().ID
	updates := 0
	scale := func(copies int) func() error { return func() error { n.scale("builder", copies); return nil } }
	for _, do := range []func() error{
		func() error { _, err := n.AddNoteWith("lead", "Run make first.", ""); return err },
		func() error { _, err := n.AddNoteWith("lead", "Watch the merge.", task); return err },
		scale(2),
		func() error { _, err := n.AddNoteWith("lead", "Builder-2 has the page.", ""); return err },
		scale(1),
		func() error { return n.RemoveOwnNote("lead", "N-3") },
		func() error { return n.endTask(task) },
		func() error { return n.AddRule("lead", "Never merge on a Friday.") },
	} {
		if err := do(); err != nil {
			t.Fatal(err)
		}
		if _, p := n.turn("lead"); p != last {
			updates, last = updates+1, p
		}
	}
	if n.Member("lead").sess().ID != session {
		t.Fatal("the session changed on the way")
	}
	t.Logf("prompt updates in the session: %d", updates)
	if updates != 1 || !strings.Contains(last, "Never merge on a Friday.") {
		t.Fatalf("%d prompt updates, want 1 (the rule)", updates)
	}
}
