package web

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/factory"
)

const promptFront = "---\nworkerRole: implement   # keep me\n---\n"

const promptFull = promptFront + `## Role

You build.

## What it does

- Old work.

### A smaller heading

- More old work.

## What it must not do

- Never merge.

## How it reports

Short.

## When the work counts as done

- Always: the tests pass

## Project facts

Go project.
`

// promptEnv is a team whose Builder has a known worker.md, and the two ways
// to change it: the page and the Lead's tool.
type promptEnv struct {
	*leadEnv
	path string
}

func startPrompt(t *testing.T, content string) *promptEnv {
	t.Helper()
	e := &promptEnv{leadEnv: startLead(t)}
	e.path = filepath.Join(factory.DefDir(e.f().Project), "workers", "builder", "worker.md")
	e.put(content)
	return e
}

func (e *promptEnv) put(content string) {
	e.t.Helper()
	if err := os.WriteFile(e.path, []byte(content), 0o644); err != nil {
		e.t.Fatal(err)
	}
	if err := e.f().Reload(); err != nil {
		e.t.Fatal(err)
	}
}

func (e *promptEnv) file(want string) {
	e.t.Helper()
	b, err := os.ReadFile(e.path)
	if err != nil {
		e.t.Fatal(err)
	}
	if string(b) != want {
		e.t.Fatalf("worker.md is\n%s\nwant\n%s", b, want)
	}
}

// send changes the Builder's prompt one way; more is sent with it. It gives
// whether it was done, and the error.
type send func(e *promptEnv, sections map[string]string, more map[string]any) (bool, string)

var promptWays = map[string]send{
	"page": func(e *promptEnv, sections map[string]string, more map[string]any) (bool, string) {
		body := map[string]any{"sections": sections}
		for k, v := range more {
			body[k] = v
		}
		resp, b := e.do("PATCH", "/api/f/"+e.id+"/members/builder", e.origin(), body, nil)
		var out struct{ Error string }
		json.Unmarshal(b, &out)
		return resp.StatusCode == 200, out.Error
	},
	"team_seat": func(e *promptEnv, sections map[string]string, more map[string]any) (bool, string) {
		body := map[string]any{"action": "set", "member": "builder", "reason": "a test", "sections": sections}
		for k, v := range more {
			body[k] = v
		}
		c, b := e.call("lead", "team_seat", body)
		return c == 200, b
	},
}

func bothWays(t *testing.T, content string, test func(t *testing.T, e *promptEnv, set send)) {
	t.Helper()
	for name, set := range promptWays {
		t.Run(name, func(t *testing.T) { test(t, startPrompt(t, content), set) })
	}
}

// The sections that were not sent stay; a name is a key or a heading, in
// any case; empty text removes a section.
func TestAPromptChangeKeepsTheOtherSections(t *testing.T) {
	does := "- Old work.\n\n### A smaller heading\n\n- More old work."
	with := func(old, new string) string { return strings.Replace(promptFull, old, new, 1) }
	cases := []struct {
		name string
		sec  map[string]string
		want string
	}{
		// The Lead's call of Dec 22, which left an empty prompt.
		{"the call of Dec 22", map[string]string{"What it does": "- New work."}, with(does, "- New work.")},
		{"a key", map[string]string{"never": "- Never push."}, with("- Never merge.", "- Never push.")},
		{"odd case", map[string]string{" hOW it REPORTS ": "Long.", "FACTS": "Rust."}, strings.Replace(with("Short.", "Long."), "Go project.", "Rust.", 1)},
		{"empty text", map[string]string{"never": "", "What it does": "- New work."}, strings.Replace(with(does, "- New work."), "## What it must not do\n\n- Never merge.\n\n", "", 1)},
		{"blank text", map[string]string{"facts": " \n "}, with("\n## Project facts\n\nGo project.\n", "")},
		{"its own heading in the text", map[string]string{"report": "## How it reports\n\nLong."}, with("Short.", "Long.")},
		{"nothing sent", map[string]string{}, promptFull},
	}
	for way, set := range promptWays {
		t.Run(way, func(t *testing.T) {
			e := startPrompt(t, promptFull)
			for _, c := range cases {
				e.put(promptFull)
				ok, msg := set(e, c.sec, map[string]any{"thinking": "low"})
				if !ok {
					t.Fatalf("%s: refused: %s", c.name, msg)
				}
				t.Log(c.name)
				e.file(c.want)
			}
		})
	}
}

// The page may send every section it holds, as it reads them.
func TestSavingInThePromptEditor(t *testing.T) {
	e := startPrompt(t, promptFull)
	read := func() map[string]string {
		_, b := e.do("GET", "/api/f/"+e.id+"/members/builder", e.origin(), nil, nil)
		var out struct{ Sections map[string]string }
		json.Unmarshal(b, &out)
		return out.Sections
	}
	sec := read()
	if len(sec) != 6 {
		t.Fatalf("sections %q", sec)
	}
	sec["role"], sec["done"] = "You build well.", ""
	if ok, msg := promptWays["page"](e, sec, nil); !ok {
		t.Fatal(msg)
	}
	e.file(strings.Replace(strings.Replace(promptFull, "You build.", "You build well.", 1), "## When the work counts as done\n\n- Always: the tests pass\n\n", "", 1))
	if got := read(); got["role"] != "You build well." || got["done"] != "" || got["facts"] != "Go project." {
		t.Fatalf("read again: %q", got)
	}
}

// A wrong name, one section named twice, or a prompt left empty is refused
// in plain words, and nothing in the same call is done.
func TestAPromptChangeIsRefusedWhole(t *testing.T) {
	six := []string{"Role (role)", "What it does (does)", "What it must not do (never)", "How it reports (report)", "When the work counts as done (done)", "Project facts (facts)", "Nothing was changed"}
	all := map[string]string{"role": "", "What it does": "", "never": "", "report": " ", "done": "\n", "facts": ""}
	cases := []struct {
		name string
		sec  map[string]string
		want []string
	}{
		{"an unknown name", map[string]string{"What it does": "- New work.", "Duties": "x"}, append([]string{`"Duties"`}, six...)},
		{"a section named twice", map[string]string{"does": "a", "What it does": "b"}, append([]string{"What it does", "twice"}, six...)},
		{"no prompt left", all, []string{"Builder", "no prompt at all", "Nothing was changed"}},
		{"only a heading left", map[string]string{"role": "## Role", "does": "", "never": "", "report": "", "done": "", "facts": ""}, []string{"no prompt at all"}},
	}
	bothWays(t, promptFull, func(t *testing.T, e *promptEnv, set send) {
		before, _ := json.Marshal(e.f().Members())
		for _, c := range cases {
			ok, msg := set(e, c.sec, map[string]any{"thinking": "low", "displayName": "Maker"})
			if ok {
				t.Fatalf("%s: not refused", c.name)
			}
			for _, w := range c.want {
				if !strings.Contains(msg, w) {
					t.Errorf("%s: %q lacks %q", c.name, msg, w)
				}
			}
			e.file(promptFull)
			if after, _ := json.Marshal(e.f().Members()); string(after) != string(before) {
				t.Errorf("%s: the member changed from %s to %s", c.name, before, after)
			}
		}
	})
}

// What stands in worker.md outside a plain set of six headings is kept: a
// hand edit rig-roll has not read yet, a heading given twice, a heading of
// its own, text before the first heading, and Windows line ends.
func TestAPromptChangeKeepsAHandWrittenFile(t *testing.T) {
	bothWays(t, promptFull, func(t *testing.T, e *promptEnv, set send) {
		hand := promptFront + "Hello.\n\n## Role\n\nYou build.\n\n## House rules\n\nBe kind.\n\n## Project facts\n\nOne.\n\n## What it does\n\nOld.\n\n## Project facts\n\nTwo.\n"
		want := promptFront + "## Role\n\nHello.\n\nYou build.\n\n## House rules\n\nBe kind.\n\n## What it does\n\nNew.\n\n## Project facts\n\nOne.\n\nTwo.\n"
		for _, nl := range []string{"\n", "\r\n"} {
			// Written past rig-roll, so only the file has it.
			os.WriteFile(e.path, []byte(strings.ReplaceAll(hand, "\n", nl)), 0o644)
			if ok, msg := set(e, map[string]string{"does": "New."}, nil); !ok {
				t.Fatal(msg)
			}
			e.file(strings.ReplaceAll(want, "\n", nl))
		}
	})
}

// The activity line names what changed by its headings, in the page's
// order, and only that.
func TestTheActivityNamesTheChangedSections(t *testing.T) {
	e := startPrompt(t, promptFull)
	set := func(sec map[string]string) {
		t.Helper()
		if ok, msg := promptWays["team_seat"](e, sec, nil); !ok {
			t.Fatal(msg)
		}
	}
	set(map[string]string{"FACTS": "Rust.", "does": "- New work.", "role": "You build."})
	e.activity("settings (prompt What it does, Project facts): a test.")
	set(map[string]string{"role": "You build."})
	e.activity("settings (prompt unchanged): a test.")
}

func TestTheSeatToolNamesTheSections(t *testing.T) {
	b, err := os.ReadFile("../factory/rigroll-tools.ts")
	if err != nil {
		t.Fatal(err)
	}
	_, line, _ := strings.Cut(string(b), "sections: { type: \"object\"")
	line, _, _ = strings.Cut(line, "\n")
	for _, s := range factory.Sections {
		if !strings.Contains(line, s.Key+" ("+s.Heading+")") {
			t.Errorf("the description lacks %s (%s): %s", s.Key, s.Heading, line)
		}
	}
	if !strings.Contains(line, "sections you do not send are kept") {
		t.Errorf("it does not say the others are kept: %s", line)
	}
}

// A refused save keeps the editor's text as not saved, so leaving still
// warns and Save prompt can be pressed again. Only what changed is sent: a
// rule added meanwhile stays.
func TestARefusedPromptStaysUnsaved(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "patchMember") + fn(t, src, "promptChanged") + fn(t, src, "promptSave") + `
const PROMPT_SECS = [['role'], ['rules']], sends = [];
let save, fails = true;
function h(tag, attrs) { if (tag === 'button') save = attrs.onclick; return tag; }
async function api(m, p, body) { sends.push(JSON.stringify(body)); if (fails) throw new Error('refused'); }
function toast() {} function render() {} function soon() {} function loadFactory() {}
const PROMPT_LEAVE = '';
const S = { fid: 'f', promptFor: 'builder', prompt: { sections: { role: 'New.', rules: '- Old.' }, was: { role: 'Old.', rules: '- Old.' }, path: 'p', dirty: true } };
(async () => {
  promptSave({ name: 'builder' });
  await save(); const a = S.prompt.dirty;
  fails = false; await save();
  console.log(a + '|' + S.prompt.dirty + '|' + sends[1]);
})();
`
	if got := node(t, js); got != `true|false|{"sections":{"role":"New."}}` {
		t.Fatalf("dirty after a refused and a done save: %s", got)
	}
}

// The Rules are the owner's: the page changes them, the Lead cannot.
func TestOnlyTheOwnerChangesTheRules(t *testing.T) {
	e := startPrompt(t, promptFull)
	if ok, msg := promptWays["page"](e, map[string]string{"rules": "- Never push."}, nil); !ok {
		t.Fatal(msg)
	}
	want := promptFull + "\n## Rules\n\n- Never push.\n"
	e.file(want)
	for _, key := range []string{"rules", " RULES "} {
		for _, text := range []string{"", "- Push."} {
			ok, msg := promptWays["team_seat"](e, map[string]string{"does": "- New work.", key: text}, map[string]any{"thinking": "low"})
			if ok || !strings.Contains(msg, "are the owner's") || !strings.Contains(msg, "Nothing was changed.") {
				t.Fatalf("the Lead's rules %q: %v %s", text, ok, msg)
			}
			e.file(want)
		}
	}
	// Its other changes leave them as they are.
	if ok, msg := promptWays["team_seat"](e, map[string]string{"facts": "Rust.", "rules": "- Never push."}, nil); !ok {
		t.Fatal(msg)
	}
	e.file(strings.Replace(want, "Go project.", "Rust.", 1))
}
