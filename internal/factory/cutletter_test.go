package factory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"rigroll/internal/pirun"
)

// ae is n letters of two bytes each.
func ae(n int) string { return strings.Repeat("ä", n) }

// Text shortened to n characters keeps its letters whole and ends with "…".
func TestACutCountsLettersAndKeepsThemWhole(t *testing.T) {
	// The "a" in front puts an even byte limit in the middle of a letter.
	long := "a" + ae(9000)
	is := func(what, got string, n int) {
		t.Helper()
		if want := "a" + ae(n-2) + "…"; got != want {
			t.Errorf("%s: %d characters, valid %v, ends %q", what, utf8.RuneCountInString(got), utf8.ValidString(got), got[max(0, len(got)-12):])
		}
	}
	is("a tool's command", argsSaid(map[string]any{"command": long}), 300)
	is("a first line", firstLine(long), 140)
	b, _ := json.Marshal(map[string]any{"ab": long})
	if got := argsSaid(map[string]any{"ab": long}); got != string([]rune(string(b))[:299])+"…" {
		t.Errorf("other arguments: valid %v, %q", utf8.ValidString(got), got[len(got)-12:])
	}
	if got, want := titleOf(ae(80)), ae(59)+"…"; got != want {
		t.Errorf("a title: %q", got)
	}

	f := open(t, project(t, linear, "analyst:spec", "builder:implement"))
	m := f.chatMember("builder")
	line := func(v map[string]any) []byte { b, _ := json.Marshal(v); return b }
	m.onEvent(pirun.Event{Type: "tool_execution_start", Line: line(map[string]any{"toolCallId": "1", "toolName": "codemode", "args": map[string]any{"code": long}})})
	m.onEvent(pirun.Event{Type: "tool_execution_end", Line: line(map[string]any{"toolCallId": "1", "toolName": "codemode", "result": map[string]any{"content": []map[string]any{{"type": "text", "text": long}}}})})
	raw := map[string]string{}
	for _, e := range f.log.since(0) {
		raw[e.Kind] = e.Raw
	}
	is("a tool's arguments", raw["tool"], 8000)
	is("a tool's result", raw["tool_end"], 4000)
}

// A title saved with the old mark "..." is not taken for a new name.
func TestAnOldCutTitleIsNotARename(t *testing.T) {
	piece := ae(80)
	for title, want := range map[string]bool{ae(57) + "...": false, titleOf(piece): false, "New name": true, "Other...": true} {
		if renamed(title, piece) != want {
			t.Errorf("renamed(%q) is %v", title, !want)
		}
	}
}

// A limit in bytes still counts bytes, and cuts at the edge of a letter.
func TestAByteLimitCutsAtTheEdgeOfALetter(t *testing.T) {
	whole := func(what, got string, most int) {
		t.Helper()
		if !utf8.ValidString(got) || len(got) > most || !strings.Contains(got, "ää") {
			t.Errorf("%s: %d bytes, valid %v", what, len(got), utf8.ValidString(got))
		}
	}
	end := ae(checkKeep*3/4) + "a"
	b := &tailBuffer{}
	b.Write([]byte(end))
	whole("the check's end", b.String(), checkKeep)
	b = &tailBuffer{}
	b.Write([]byte(ae(checkKeep) + "a")) // long enough for Write to cut
	whole("a longer check's end", b.String(), checkKeep)

	d := &Decision{Check: &CheckResult{Command: "go test", Code: 1, Output: ae(1500) + "a"}}
	whole("the check on a merge card", checkWordsOf(&Item{}, d, "go test", "check.txt"), 2500)

	whole("the design tool's words", (&Factory{}).designText("/x/launcher", t.TempDir(), "a"+ae(20000)), 30100)

	dir := project(t, linear, "analyst:spec", "builder:implement")
	os.WriteFile(filepath.Join(DefDir(dir), "workers", "builder", "worker.md"),
		[]byte("---\nworkerRole: implement\nx-rig-roll:\n  extras: [git]\n---\n## Role\n\nYou build.\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "big.txt"), []byte("x\n"), 0o644)
	git(t, dir, "add", "big.txt")
	git(t, dir, "commit", "-qm", "big")
	f := open(t, dir)
	f.chatMember("builder").dir = dir
	// One of the two puts the byte limit in the middle of a letter.
	for _, pad := range []string{"", "a"} {
		os.WriteFile(filepath.Join(dir, "big.txt"), []byte(pad+ae(40000)+"\n"), 0o644)
		got, err := f.GitView("builder", "diff", "big.txt", "")
		if err != nil {
			t.Fatal(err)
		}
		whole("git's output", got, 60100)
	}

	r := f.runCheckOn([]string{"T-1"}, "cat out.txt", false, func(dir string) (string, []string, error) {
		os.MkdirAll(dir, 0o755)
		return "", nil, os.WriteFile(filepath.Join(dir, "out.txt"), []byte(ae(3000)+"a"), 0o644)
	})
	if r == nil || !r.OK {
		t.Fatalf("the check: %+v", r)
	}
	whole("the check's result", r.Output, 4000+len("…"))
}

// A note's limit counts characters.
func TestTheNoteLimitCountsCharacters(t *testing.T) {
	f := open(t, project(t, linear, "analyst:spec", "builder:implement"))
	for n, ok := range map[int]bool{4000: true, 4001: false} {
		if _, err := f.addNote("builder", Note{Text: ae(n)}, false); (err == nil) != ok {
			t.Errorf("a note of %d letters: %v", n, err)
		}
		add, _ := json.Marshal(map[string]any{"add": []string{ae(n)}})
		if _, _, err := cleanNotes(nil, add, map[string]string{}, now()); (err == nil) != ok {
			t.Errorf("a cleanup's note of %d letters: %v", n, err)
		}
		// A retro's rule that is too long is cut, not thrown away.
		p := &retroProposal{Shows: "x", Figure: "y", Change: retroChange{Type: "rule", Member: "builder", Text: ae(n)}}
		if err := f.checkProposal(p); err != nil || utf8.RuneCountInString(p.Change.Text) != 4000 {
			t.Errorf("a rule of %d letters: %v", n, err)
		}
	}
}

// A capital first letter keeps a name's letters whole.
func TestACapitalLetterStaysWhole(t *testing.T) {
	for got, want := range map[string]string{title("über-team"): "Über team", stageDone("über"): "Über is done.", laneName("über"): "Über"} {
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
