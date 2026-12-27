package factory

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// The retro's look at junk code (retrolook.go).

const junkLookMatch = "· junk look]"

// mergedWork is a task whose new file of n lines was merged just now.
func mergedWork(t *testing.T, f *Factory, dir, id, file string, n int) {
	t.Helper()
	base := git(t, dir, "rev-parse", "--abbrev-ref", "HEAD")
	git(t, dir, "checkout", "-q", "-b", "w-"+id)
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "%s line %d\n", file, i)
	}
	if err := os.WriteFile(filepath.Join(dir, file), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", file)
	git(t, dir, "commit", "-q", "-m", id)
	git(t, dir, "checkout", "-q", strings.TrimSpace(base))
	git(t, dir, "merge", "-q", "--no-ff", "--no-edit", "w-"+id)
	commit := strings.TrimSpace(git(t, dir, "rev-parse", "HEAD"))
	f.mu.Lock()
	defer f.mu.Unlock()
	it := mergedItem(id, time.Now())
	it.Created, it.MergeCommit = now(), commit
	f.items[id] = it
	f.saveItem(it)
}

func findings(list ...string) string {
	return "Read them.\n\n```json\n{\"findings\": [" + strings.Join(list, ", ") + "], \"notRead\": []}\n```"
}

func finding(kind, file, lines, proof string) string {
	return fmt.Sprintf(`{"type": %q, "file": %q, "lines": %q, "what": "nobody calls it", "proof": %q, "action": "delete"}`, kind, file, lines, proof)
}

func junkReply(junk string) string {
	return "```json\n{\"proposals\": [], \"last\": \"\", \"junk\": " + quoted(junk) + "}\n```"
}

func lookTeam(t *testing.T) (*Factory, string) {
	t.Helper()
	was := lookTick
	lookTick = 20 * time.Millisecond
	t.Cleanup(func() { lookTick = was })
	dir := project(t, linear, "analyst:spec", "builder:implement")
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	return f, dir
}

func retroNow(t *testing.T, f *Factory) {
	t.Helper()
	if _, err := f.RetroNow(); err != nil {
		t.Fatal(err)
	}
}

func TestTheRetroLooksAtWhatWasMergedAndKeepsAFigure(t *testing.T) {
	was := lookMostLines
	lookMostLines = 12
	t.Cleanup(func() { lookMostLines = was })
	log := pitest.Use(t,
		pitest.Rule{Match: junkLookMatch, Once: true, Reply: findings(
			finding("Comments", "a.go", "1-2", "grep: none"),
			finding("comments", "./a.go", "3", "grep: none"),
			finding("unused", "a.go", "4", "grep: none"),
			finding("unused", "a.go", "5", ""),             // no proof
			finding("errors", "README.md", "1", "grep"),    // not given
			finding("comments", "b.go", "3-4", "grep"),     // past the limit
			finding("copies", "a.go", "9", "grep: none"))}, // stays
		pitest.Rule{Match: junkLookMatch, Reply: findings()},
		pitest.Rule{Match: retroMatch, Reply: junkReply("None of them is worth a task.")},
	)
	f, dir := lookTeam(t)
	mergedWork(t, f, dir, "T-1", "a.go", 10)
	mergedWork(t, f, dir, "T-2", "b.go", 4)
	// The text has moved since: it says line 1 and stands on 8 and 9.
	os.MkdirAll(filepath.Join(f.dir, "cleanup"), 0o755)
	os.WriteFile(filepath.Join(f.dir, "cleanup", "stays.jsonl"), []byte("not json\n"+
		`{"file":"a.go","from":1,"to":2,"type":"comments","why":"the owner wants it","text":"a.go line 8\na.go line 9"}`+"\n"+
		`{"file":"a.go","from":1,"to":1,"type":"comments","why":"gone","text":"not there any more"}`+"\n"), 0o644)
	retroNow(t, f)
	entry := retroEntries(t, f, 1)[0]

	looks := promptsMarked(t, log, junkLookMatch)
	if len(looks) != 1 {
		t.Fatalf("%d looks", len(looks))
	}
	for _, want := range []string{"- a.go: 1-10\n", "- b.go: 1-2\n", "- a.go:8-9 (comments): the owner wants it"} {
		if !strings.Contains(looks[0], want) {
			t.Errorf("the look is not given %q:\n%s", want, looks[0])
		}
	}
	for _, not := range []string{"a.go line 3", "not there any more", "gone"} {
		if strings.Contains(looks[0], not) {
			t.Errorf("the look is given %q", not)
		}
	}
	lead := promptsMarked(t, log, "· retro]")
	const figure = "250.0 junk findings per 1,000 lines (3 in 12 lines); most: comments 2, unused 1"
	for _, want := range []string{figure, "written in T-1", "no figure to compare with", "Not read: 2 lines in 1 file: b.go (2 lines).", `add "junk"`} {
		if !strings.Contains(lead[0], want) {
			t.Errorf("the Lead is not given %q:\n%s", want, lead[0])
		}
	}
	if strings.Contains(lead[0], "a.go line") || strings.Contains(lead[0], "a.go:5") {
		t.Errorf("the Lead got code or a dropped finding:\n%s", lead[0])
	}
	for _, want := range []string{"Junk code: " + figure, "Read 12 of 14 lines", "b.go (2 lines)", "What follows: None of them is worth a task."} {
		if !strings.Contains(entry.Why, want) {
			t.Errorf("the entry has no %q:\n%s", want, entry.Why)
		}
	}
	if cards := retroCards(f); len(cards) != 0 {
		t.Errorf("cards: %v", cards)
	}
	// The look read and could write nothing.
	f.mu.Lock()
	session := ""
	for id, s := range f.st.Sessions {
		if s.Work == "look" {
			session = id
		}
	}
	f.mu.Unlock()
	args := strings.Join(startArgs(t, dir, strings.TrimPrefix(session, "test-")), " ")
	if !strings.Contains(args, "--tools read,grep,find,ls,log_search ") || !strings.Contains(args, filepath.Join("skills", "slop-check")) {
		t.Errorf("the look's Pi: %s", args)
	}

	// The next retro looks only at what was merged since, and sees the figure.
	time.Sleep(1100 * time.Millisecond) // times are whole seconds
	mergedWork(t, f, dir, "T-3", "c.go", 5)
	retroNow(t, f)
	entry = retroEntries(t, f, 2)[0]
	looks, lead = promptsMarked(t, log, junkLookMatch), promptsMarked(t, log, "· retro]")
	if len(looks) != 2 || !strings.Contains(looks[1], "- c.go: 1-5\n") || strings.Contains(looks[1], "a.go:") || strings.Contains(looks[1], "- a.go") {
		t.Fatalf("the second look:\n%s", looks[len(looks)-1])
	}
	for _, want := range []string{"This time: 0.0 junk findings per 1,000 lines (0 in 5 lines).", "The retro before: " + figure} {
		if !strings.Contains(lead[1], want) {
			t.Errorf("the Lead is not given %q:\n%s", want, lead[1])
		}
	}
	if !strings.Contains(entry.Why, "Nothing was found, so no task.") || !strings.Contains(entry.Why, "The retro before: "+figure) {
		t.Errorf("the second entry:\n%s", entry.Why)
	}
}

func TestARetroWithNothingToLookAtSaysSo(t *testing.T) {
	log := pitest.Use(t, pitest.Rule{Match: retroMatch, Reply: junkReply("")})
	f, _ := lookTeam(t)
	addMerged(f, 1, 2) // no merge commits
	retroNow(t, f)
	why := retroEntries(t, f, 1)[0].Why
	if !strings.Contains(why, "Junk code: nothing to look at") || !strings.Contains(why, "No merge commit to read for T-1, T-2.") || strings.Contains(why, "per 1,000") {
		t.Errorf("the entry:\n%s", why)
	}
	if looks := promptsMarked(t, log, junkLookMatch); len(looks) != 0 {
		t.Errorf("a look: %v", looks)
	}
}

func TestNoLookWhereTheSkillIsOffOrInAResearchTeam(t *testing.T) {
	for name, off := range map[string]func(*Factory){
		"switched off": func(f *Factory) { f.st.Members["lead"].ToolsOff = []string{"skill:slop-check"} },
		"research":     func(f *Factory) { f.def.Report = true },
		"no git":       func(f *Factory) { f.git = false },
	} {
		t.Run(name, func(t *testing.T) {
			log := pitest.Use(t, pitest.Rule{Match: retroMatch, Reply: junkReply("")})
			f, dir := lookTeam(t)
			mergedWork(t, f, dir, "T-1", "a.go", 3)
			f.mu.Lock()
			off(f)
			f.mu.Unlock()
			retroNow(t, f)
			why := retroEntries(t, f, 1)[0].Why
			lead := promptsMarked(t, log, "· retro]")
			if strings.Contains(why, "Junk code") || strings.Contains(lead[0], "Junk code") || len(promptsMarked(t, log, junkLookMatch)) != 0 || retroState(f).Look != nil {
				t.Errorf("there was a look:\n%s", why)
			}
		})
	}
}

func TestALookThatFailsDoesNotStopTheRetro(t *testing.T) {
	for name, rule := range map[string]pitest.Rule{
		"unreadable": {Match: junkLookMatch, Reply: "I saw nothing odd."},
		"error":      {Match: junkLookMatch, Fail: "401 authentication_error: invalid x-api-key"},
	} {
		t.Run(name, func(t *testing.T) {
			pitest.Use(t, rule, pitest.Rule{Match: retroMatch, Reply: junkReply("")})
			f, dir := lookTeam(t)
			mergedWork(t, f, dir, "T-1", "a.go", 3)
			retroNow(t, f)
			e := retroEntries(t, f, 1)[0]
			if e.Title != "Retro 1: no proposal" || !strings.Contains(e.Why, "Junk code: the look failed (") || strings.Contains(e.Why, "per 1,000") {
				t.Errorf("%s:\n%s", e.Title, e.Why)
			}
		})
	}
}

// A look that was cut goes on in its session; a finished one is not run again.
func TestARestartNeitherLosesTheLookNorRunsItTwice(t *testing.T) {
	gate, lead := pitest.NewGate(t), pitest.NewGate(t)
	log := pitest.Use(t, pitest.Rule{Match: junkLookMatch, Until: gate.File})
	f, dir := lookTeam(t)
	mergedWork(t, f, dir, "T-1", "a.go", 3)
	retroNow(t, f)
	waitFor(t, "the look", func() bool { return len(promptsMarked(t, log, junkLookMatch)) == 1 })
	f.Close()

	rules := func(leadUntil string) string {
		return pitest.Use(t, pitest.Rule{Match: junkLookMatch, Reply: findings(finding("unused", "a.go", "1", "grep: none"))},
			pitest.Rule{Match: retroMatch, Reply: junkReply("No task."), Until: leadUntil})
	}
	log = rules(lead.File)
	f = openTeam(t, dir)
	t.Cleanup(f.Close)
	waitFor(t, "the Lead's turn", func() bool { return len(promptsMarked(t, log, "· retro]")) == 1 })
	looks := promptsMarked(t, log, junkLookMatch)
	if len(looks) == 0 || !strings.Contains(looks[len(looks)-1], "restarted while you were on this look") {
		t.Fatalf("the cut look did not go on: %v", looks)
	}
	f.Close()

	log = rules("")
	f = openTeam(t, dir)
	t.Cleanup(f.Close)
	why := retroEntries(t, f, 1)[0].Why
	if n := len(promptsMarked(t, log, junkLookMatch)); n != 0 {
		t.Errorf("the finished look ran again: %d prompts", n)
	}
	if !strings.Contains(why, "(1 in 3 lines); most: unused 1") {
		t.Errorf("the entry:\n%s", why)
	}
}

// What is left of the look after the Lead's turn failed is used by the next
// retro, and a held team starts none.
func TestAFinishedLookWaitsForARetroThatEnds(t *testing.T) {
	log := pitest.Use(t,
		pitest.Rule{Match: junkLookMatch, Reply: findings()},
		pitest.Rule{Match: "L-1 · retro]", Fail: "401 authentication_error: invalid x-api-key"},
		pitest.Rule{Match: retroMatch, Reply: junkReply("")},
	)
	f, dir := lookTeam(t)
	mergedWork(t, f, dir, "T-1", "a.go", 3)
	retroNow(t, f)
	waitFor(t, "the failed turn", func() bool { return said(f, "Retro 1 did not end") })
	retroNow(t, f)
	why := retroEntries(t, f, 1)[0].Why
	if n := len(promptsMarked(t, log, junkLookMatch)); n != 1 || !strings.Contains(why, "(0 in 3 lines)") {
		t.Errorf("%d looks; the entry:\n%s", n, why)
	}
}

// notRead is the look's reply that names files it did not get to.
func notRead(files string, list ...string) string {
	return strings.Replace(findings(list...), `"notRead": []`, `"notRead": [`+files+`]`, 1)
}

// A file named twice is taken off once, and one with a finding was read.
func TestWhatTheLookDidNotReadIsCountedOnce(t *testing.T) {
	pitest.Use(t,
		pitest.Rule{Match: junkLookMatch, Reply: notRead(`"a.go", "b.go:1-2", "b.go:3-4"`, finding("unused", "a.go", "1", "grep: none"))},
		pitest.Rule{Match: retroMatch, Reply: junkReply("No task.")},
	)
	f, dir := lookTeam(t)
	mergedWork(t, f, dir, "T-1", "a.go", 3)
	mergedWork(t, f, dir, "T-2", "b.go", 4)
	retroNow(t, f)
	why := retroEntries(t, f, 1)[0].Why
	for _, want := range []string{"(1 in 3 lines)", "Read 3 of 7 lines", "Not read: 4 lines in 1 file: b.go (4 lines)."} {
		if !strings.Contains(why, want) {
			t.Errorf("the entry has no %q:\n%s", want, why)
		}
	}
}

// A look that read nothing failed: the next one looks at the same time again.
func TestALookThatReadNothingLooksAgain(t *testing.T) {
	log := pitest.Use(t,
		pitest.Rule{Match: junkLookMatch, Reply: notRead(`"a.go"`)},
		pitest.Rule{Match: retroMatch, Reply: junkReply("")},
	)
	f, dir := lookTeam(t)
	mergedWork(t, f, dir, "T-1", "a.go", 3)
	retroNow(t, f)
	why := retroEntries(t, f, 1)[0].Why
	if !strings.Contains(why, "the look failed (it read none of the lines it was given)") || strings.Contains(why, "per 1,000") {
		t.Errorf("the entry:\n%s", why)
	}
	time.Sleep(1100 * time.Millisecond) // times are whole seconds
	retroNow(t, f)
	retroEntries(t, f, 2)
	looks := promptsMarked(t, log, junkLookMatch)
	if len(looks) != 2 || !strings.Contains(looks[1], "- a.go: 1-3\n") || !strings.Contains(looks[1], "merged at any time until now") {
		t.Errorf("%d looks:\n%s", len(looks), looks[len(looks)-1])
	}
}

// A pause starts no look and holds one under way, whose time limit does not
// count the pause; Resume lets both go on.
func TestAPauseStartsNoLookAndDoesNotFailOneUnderWay(t *testing.T) {
	was := lookLongest
	lookLongest = 4 * time.Second
	t.Cleanup(func() { lookLongest = was })
	gate := pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: junkLookMatch, Until: gate.File, Reply: findings(finding("unused", "a.go", "1", "grep: none"))},
		pitest.Rule{Match: retroMatch, Reply: junkReply("No task.")},
	)
	f, dir := lookTeam(t)
	mergedWork(t, f, dir, "T-1", "a.go", 3)
	f.Pause("you", "", "")
	retroNow(t, f)
	time.Sleep(300 * time.Millisecond) // many ticks of the look's loop
	if n := len(promptsMarked(t, log, junkLookMatch)); n != 0 {
		t.Fatalf("a look started in a pause: %d", n)
	}
	f.Resume()
	waitFor(t, "the look", func() bool { return len(promptsMarked(t, log, junkLookMatch)) == 1 })
	f.Pause("you", "", "")
	if got := f.Hold("lead-look"); got != "wait" {
		t.Fatalf("the look's next model call: %q", got)
	}
	time.Sleep(lookLongest + 500*time.Millisecond)
	f.Resume()
	if got := f.Hold("lead-look"); got != "go" {
		t.Fatalf("after Resume: %q", got)
	}
	gate.Open()
	why := retroEntries(t, f, 1)[0].Why
	if !strings.Contains(why, "(1 in 3 lines)") {
		t.Errorf("the entry:\n%s", why)
	}
}
