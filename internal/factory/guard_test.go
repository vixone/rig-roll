package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// fenced is a team whose Builder is on T-1, in T-1's worktree.
func fenced(t *testing.T, dir string) (f *Factory, wt string) {
	t.Helper()
	f = heldOpen(t, dir)
	newTask(f, "Change the README")
	wt = filepath.Join(dir, ".rig-roll", "tasks", "T-1")
	if f.git {
		git(t, dir, "worktree", "add", "-q", "-b", "rig-roll/T-1", wt)
		f.mu.Lock()
		f.items["T-1"].Work = taskWork("T-1")
		f.mu.Unlock()
	} else {
		wt = dir
	}
	m := f.Member("builder")
	m.mu.Lock()
	m.dir, m.current = wt, "T-1"
	m.mu.Unlock()
	return f, wt
}

func TestEditAndWriteInTheCheckoutAreRefused(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	f, wt := fenced(t, dir)
	readme, inWT := filepath.Join(dir, "README.md"), filepath.Join(wt, "README.md")
	link := filepath.Join(wt, "shortcut")
	if err := os.Symlink(dir, link); err != nil {
		t.Skip("no links here")
	}
	os.Symlink(filepath.Join(dir, "not-there-yet.md"), filepath.Join(wt, "dangling"))
	for _, tool := range []string{"edit", "write"} {
		for _, p := range []string{readme, "../../../README.md", "shortcut/README.md", filepath.Join(link, "README.md"), "file://" + readme} {
			got := f.Guard("builder-1", tool, p, "")
			if !strings.Contains(got, "only by the owner's merge") || !strings.Contains(got, inWT) {
				t.Errorf("%s %s: %q", tool, p, got)
			}
		}
		if got := f.Guard("builder-1", tool, "dangling", ""); !strings.Contains(got, filepath.Join(wt, "not-there-yet.md")) {
			t.Errorf("%s through a dangling link: %q", tool, got)
		}
		// Another task's worktree, and rig-roll's own files.
		if got := f.Guard("builder-1", tool, filepath.Join(dir, ".rig-roll", "tasks", "T-9", "a.go"), ""); !strings.Contains(got, filepath.Join(wt, "a.go")) {
			t.Errorf("another task's worktree: %q", got)
		}
		if got := f.Guard("builder-1", tool, filepath.Join(dir, ".rig-roll", "factory", "factory.yaml"), ""); got == "" {
			t.Error("the team's own files were writable")
		}
		for _, p := range []string{
			"README.md", inWT, "new/deep/file.go",
			filepath.Join(dir, ".rig-roll", "conversations", "T-1", "shots", "a.png"),
			filepath.Join(dir, ".rig-roll", "builder-scratch", "x"),
			filepath.Join(dir, ".rig-roll", "mocks", "index.html"),
			filepath.Join(t.TempDir(), "elsewhere"),
		} {
			if got := f.Guard("builder-1", tool, p, ""); got != "" {
				t.Errorf("%s %s was refused: %s", tool, p, got)
			}
		}
	}
}

func TestGitCommandsInTheCheckoutAreRefused(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	f, wt := fenced(t, dir)
	os.MkdirAll(filepath.Join(dir, ".rig-roll", "builder-scratch"), 0o755)
	with := strings.NewReplacer("$P", dir, "$W", wt)
	refused := []string{
		`cd $P && git add README.md && git commit -m "x"`,
		`cd "$P"; git reset --hard HEAD~1`,
		`git -C $P reset --hard HEAD~1`,
		`git -C $P -c user.name=a commit -am x`,
		`git -C ../../.. stash`,
		`cd ../../.. && git switch main`,
		`cd .. && git checkout -- README.md`, // .rig-roll has no .git of its own
		`cd ../../builder-scratch && git commit -m x`,
		`pushd $P; git merge rig-roll/T-1`,
		`(cd $P && git rebase main)`,
		`D=$P; cd $D && git cherry-pick HEAD`,
		`export D=$P && cd "${D}" && git revert HEAD`,
		`sh -c 'cd $P && git pull'`,
		`bash -lc "git -C $P restore ."`,
		"bash <<'EOF'\ncd $P\ngit am x.patch\nEOF",
		`GIT_DIR=$P/.git git commit -m x`,
		`git --git-dir=$P/.git --work-tree=$P commit -m x`,
		`env A=1 git -C $P clean -fdx`,
		`timeout 5 git -C $P commit -m x`,
		`ls && echo $(cd $P && git commit -m x)`,
		"git -C $P commit -m \"$(cat <<'EOF'\nIt's a \"fix\")\nEOF\n)\"",
		`if true; then git -C $P merge x; fi`,
		"cd $P\ngit commit -m x",
		`cd $P/internal 2>/dev/null; git stash pop`,
	}
	for _, c := range refused {
		got := f.Guard("builder-1", "bash", "", with.Replace(c))
		if !strings.Contains(got, "only by the owner's merge") || !strings.Contains(got, wt) {
			t.Errorf("not refused: %s\n%q", c, got)
		}
	}
	allowed := []string{
		`git add . && git commit -m "x"`,
		`cd $W && git reset --hard HEAD~1 && git stash && git merge main`,
		`git -C $W switch -c other`,
		`cd $P && git log --oneline -3 && git status && git diff && git show HEAD`,
		`git -C $P log`,
		`git -C $P stash list`,
		`git -C $P clean -n`,
		`git -C $P merge-base main HEAD`,
		`(cd $P && ls) && git commit -m x`,
		`cd "$SOMEWHERE" && git commit -m x`,
		`cd $(mktemp -d) && git commit -m x`,
		`cd ../../builder-scratch && git clone https://example.com/a.git lib && cd lib && git checkout v1`,
		`cd ../../builder-scratch && git init try && cd try && git commit --allow-empty -m x`,
		`cd /tmp && git commit -m x`,
		`echo "cd $P && git commit"`,
		"cat <<EOF > notes.txt\ncd $P && git commit\nEOF",
		`git commit -m "docs: say not to cd $P && git reset"`,
		`# git -C $P commit`,
	}
	for _, c := range allowed {
		if got := f.Guard("builder-1", "bash", "", with.Replace(c)); got != "" {
			t.Errorf("refused: %s\n%s", c, got)
		}
	}
	// The shell's own folder is the checkout.
	m := f.Member("builder")
	m.mu.Lock()
	m.dir = dir
	m.mu.Unlock()
	if got := f.Guard("builder-1", "bash", "", "git commit -am x"); got == "" {
		t.Error("git commit from the checkout itself was not refused")
	}
}

func TestWhichCommandsTouchTheCheckout(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	f, wt := fenced(t, dir)
	with := strings.NewReplacer("$P", dir, "$W", wt)
	for c, want := range map[string]bool{
		`cat $P/README.md`:                            false,
		`cd $P && git log && grep -r x . | head`:      false,
		`go test ./... > /tmp/out.log 2>&1`:           false,
		`cd $W && git commit -am x && python3 run.py`: false,
		`echo x > $P/README.md`:                       true,
		`cat a >> ../../../README.md`:                 true,
		`cp a.txt $P/`:                                true,
		`sed -i s/a/b/ $P/README.md`:                  true,
		`cd $P && make`:                               true,
		`git -C $P add README.md`:                     true,
		`python3 -c "open('$P/x','w')"`:               true,
		"python3 <<EOF\nopen('$P/x','w')\nEOF":        true,
		`find $P -name x -delete`:                     true,
		`rm --force=$P/README.md`:                     true,
	} {
		f.mu.Lock()
		fc := f.fenceFor(f.member("builder-1"))
		f.mu.Unlock()
		if _, got := fc.shell(with.Replace(c)); got != want {
			t.Errorf("%s: touched %v, want %v", c, got, want)
		}
	}
}

func TestALinkedProjectFolderIsReadOnly(t *testing.T) {
	for name, gitProject := range map[string]bool{"git": true, "no git": false} {
		t.Run(name, func(t *testing.T) {
			dir := project(t, linear, "analyst:spec", "builder:implement")
			if !gitProject {
				os.RemoveAll(filepath.Join(dir, ".git"))
			}
			other := t.TempDir()
			git(t, other, "init", "-q")
			f, wt := fenced(t, dir)
			if _, err := f.OpenLinked("From them.", "Linked", Origin{Project: other}, LaneBacklog); err != nil {
				t.Fatal(err)
			}
			theirs := filepath.Join(other, "API.md")
			for _, got := range []string{
				f.Guard("builder-1", "write", theirs, ""),
				f.Guard("builder-1", "edit", theirs, ""),
				f.Guard("builder-1", "bash", "", "cd "+other+" && git commit -am x"),
			} {
				if !strings.Contains(got, "may read but not change") || !strings.Contains(got, wt) {
					t.Errorf("not refused: %q", got)
				}
			}
			if got := f.Guard("builder-1", "bash", "", "cat "+theirs+"; git -C "+other+" log"); got != "" {
				t.Errorf("reading was refused: %s", got)
			}
			// It is still refused after a restart.
			f.Close()
			f, _ = Open(Options{ID: "test", Name: "Test", Project: dir})
			t.Cleanup(f.Close)
			m := f.Member("builder")
			m.mu.Lock()
			m.dir = wt
			m.mu.Unlock()
			if got := f.Guard("builder-1", "write", theirs, ""); got == "" {
				t.Error("forgotten after a restart")
			}
		})
	}
}

func TestAProjectWithoutGitIsNotFenced(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	os.RemoveAll(filepath.Join(dir, ".git"))
	f, _ := fenced(t, dir)
	for _, got := range []string{
		f.Guard("builder-1", "write", filepath.Join(dir, "README.md"), ""),
		f.Guard("builder-1", "edit", "README.md", ""),
		f.Guard("builder-1", "bash", "", "git init && git add . && git commit -m x"),
		f.Guard("builder-1", "bash", "", "git commit -m x"),
	} {
		if got != "" {
			t.Errorf("refused: %s", got)
		}
	}
}

// warned runs T-1 with a build stage that runs command while path changes
// to text, and gives the task and its merge card.
func warned(t *testing.T, dir, command, path, text string) (*Item, *Decision) {
	t.Helper()
	pitest.Use(t,
		pitest.Rule{Match: `Stage "understand"`, Reply: "Planned it.", Write: &pitest.Write{Path: "new.txt", Text: "new\n"}},
		pitest.Rule{Match: `Stage "build"`, Reply: "Built it.",
			Tools: []map[string]any{{"name": "bash", "args": map[string]any{"command": command}}},
			Write: &pitest.Write{Path: path, Text: text}})
	f := open(t, dir)
	f.Say("lead", "Add a file", "")
	d := cardShown(t, f, "T-1", "merge")
	return item(t, f, "T-1"), d
}

func checkoutWarnings(it *Item, d *Decision) (card, task string) {
	for _, e := range d.Evidence {
		if strings.HasPrefix(e, "Warning: Your checkout changed") {
			card += e
		}
	}
	for _, b := range it.Blocks {
		if b.Who == "rig-roll" && strings.HasPrefix(b.Text, "Your checkout changed") {
			task += b.Text
		}
	}
	return card, task
}

func TestTheMergeCardWarnsWhenTheCheckoutChanged(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	readme := filepath.Join(dir, "README.md")
	it, d := warned(t, dir, "echo changed > "+readme, readme, "changed\n")
	card, task := checkoutWarnings(it, d)
	for _, s := range []string{card, task} {
		if !strings.Contains(s, "README.md") || !strings.Contains(s, "build stage") || !strings.Contains(s, "Builder") {
			t.Errorf("card %q, task %q", card, task)
		}
	}
	if b, _ := os.ReadFile(readme); string(b) != "changed\n" {
		t.Errorf("rig-roll undid the change: %q", b)
	}
}

func TestNoWarningWhenTheMemberNeverTouchedTheCheckout(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	readme := filepath.Join(dir, "README.md")
	// The owner edits during the stage; the member only reads there.
	it, d := warned(t, dir, "cat "+readme, readme, "the owner's words\n")
	if card, task := checkoutWarnings(it, d); card != "" || task != "" {
		t.Errorf("card %q, task %q", card, task)
	}
}

// Pi's hook asks rig-roll before edit, write and bash, and blocks on a
// refusal.
func TestTheExtensionBlocksWhatRigRollRefuses(t *testing.T) {
	got := extRunAs(t, false, "", `const hooks = {};
mod.default({ registerTool() {}, on: (e, h) => { hooks[e] = h; } });
globalThis.fetch = async (url, o) => {
  const b = JSON.parse(o.body);
  return { ok: true, json: async () => ({ result: b.path === "/no" || b.command === "git commit" ? "No: " + url.split("/").pop() : "" }) };
};
for (const [toolName, input] of [["edit", { path: "/no" }], ["write", { path: "/yes" }], ["bash", { command: "git commit" }], ["read", { path: "/no" }]]) {
  console.log(JSON.stringify((await hooks.tool_call({ toolName, input })) ?? null));
}`)
	want := `{"block":true,"reason":"No: guard"}
null
{"block":true,"reason":"No: guard"}
null`
	if got != want {
		t.Errorf("got\n%s", got)
	}
}
