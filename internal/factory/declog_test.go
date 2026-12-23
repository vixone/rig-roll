package factory

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

func logAdd(t *testing.T, f *Factory, kind, title, why string) LogEntry {
	t.Helper()
	e, err := f.LogAdd("lead", LogIn{Kind: kind, Title: title, Why: why})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestAnEntryOutlivesAClosedTeam(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir})
	if err != nil {
		t.Fatal(err)
	}
	e, err := f.LogAdd("lead", LogIn{Kind: "Decision", Title: "  The log is a file  ", Why: "a person reads it", Task: "t-96"})
	if err != nil {
		t.Fatal(err)
	}
	if e.ID != "E-1" || e.Kind != "decision" || e.Title != "The log is a file" || e.Task != "T-96" || e.By != "lead" || e.At == "" {
		t.Fatalf("entry: %+v", e)
	}
	f.Close()
	g := open(t, dir)
	p, err := g.LogSearch(LogQuery{})
	if err != nil || len(p.Entries) != 1 || p.Entries[0].ID != "E-1" || p.Entries[0].Why != "a person reads it" {
		t.Fatalf("after reopening: %+v %v", p, err)
	}
	if e2 := logAdd(t, g, "finding", "next", ""); e2.ID != "E-2" {
		t.Fatalf("the next id: %s", e2.ID)
	}
}

func TestTwoAddsAtOnceBothLand(t *testing.T) {
	f := open(t, project(t, linear, "analyst:spec", "builder:implement"))
	var wg sync.WaitGroup
	ids := make([]string, 20)
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			e, err := f.LogAdd("lead", LogIn{Kind: "finding", Title: fmt.Sprintf("finding %d", i)})
			if err != nil {
				t.Error(err)
			}
			ids[i] = e.ID
		}(i)
	}
	wg.Wait()
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] {
			t.Fatalf("ids: %v", ids)
		}
		seen[id] = true
	}
	p, _ := f.LogSearch(LogQuery{})
	if p.All != 20 || len(p.Entries) != 20 {
		t.Fatalf("in the log: %d", p.All)
	}
}

func TestALaterEntryReplacesAnEarlierOne(t *testing.T) {
	f := open(t, project(t, linear, "analyst:spec", "builder:implement"))
	old := logAdd(t, f, "decision", "Ids are D-n", "")
	if _, err := f.LogAdd("lead", LogIn{Kind: "decision", Title: "x", Replaces: "E-9"}); err == nil || !strings.Contains(err.Error(), "no entry E-9") {
		t.Fatalf("a missing entry: %v", err)
	}
	nw, err := f.LogAdd("lead", LogIn{Kind: "decision", Title: "Ids are E-n", Replaces: "e-1"})
	if err != nil || nw.Replaces != "E-1" {
		t.Fatalf("%+v %v", nw, err)
	}
	p, _ := f.LogSearch(LogQuery{ID: old.ID})
	if len(p.Entries) != 1 || p.Entries[0].ReplacedBy != nw.ID {
		t.Fatalf("the old one: %+v", p.Entries)
	}
	if _, err := f.LogAdd("lead", LogIn{Kind: "decision", Title: "y", Replaces: "E-1"}); err == nil || !strings.Contains(err.Error(), "already replaced by E-2") {
		t.Fatalf("a replaced one again: %v", err)
	}
	out, _ := f.LogSearchTool(LogQuery{ID: "E-1"})
	if !strings.Contains(out, "REPLACED by E-2") {
		t.Fatalf("the tool: %s", out)
	}
	// A member's search leaves the replaced one out, and so does the command
	// line, which reads the file; the clean-up and the retro still see it.
	fromFile, err := SearchLog(f.Project, LogQuery{Words: "ids are"})
	if err != nil {
		t.Fatal(err)
	}
	if out, _ := f.LogSearchTool(LogQuery{Words: "ids are"}); out != fromFile || !strings.Contains(out, "Ids are E-n") || strings.Contains(out, "Ids are D-n") {
		t.Fatalf("the tool: %s\nthe file: %s", out, fromFile)
	}
	if p, _ := f.LogSearch(LogQuery{Words: "ids are"}); p.Total != 2 {
		t.Fatalf("all entries: %d", p.Total)
	}
	// The earlier line is never edited.
	data, _ := os.ReadFile(f.logPath())
	if strings.Contains(string(data), "replacedBy") {
		t.Fatalf("written: %s", data)
	}
}

func TestAnAddIsCheckedInPlainWords(t *testing.T) {
	f := open(t, project(t, linear, "analyst:spec", "builder:implement"))
	for _, c := range []struct {
		in   LogIn
		want string
	}{
		{LogIn{Kind: "idea", Title: "x"}, "decision or finding"},
		{LogIn{Kind: "decision"}, "Give the entry a title"},
		{LogIn{Kind: "decision", Title: "a\nb"}, "one line"},
		{LogIn{Kind: "decision", Title: strings.Repeat("x", 161)}, "keep it to 160"},
		{LogIn{Kind: "decision", Title: "x", Why: strings.Repeat("x", 4001)}, "keep it to 4000"},
		{LogIn{Kind: "decision", Title: "x", Task: "the big one"}, "such as T-12"},
	} {
		if _, err := f.LogAdd("lead", c.in); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v", c.in, err)
		}
	}
}

func TestAnEmptyLogAndACutLastLine(t *testing.T) {
	f := open(t, project(t, linear, "analyst:spec", "builder:implement"))
	if out, err := f.LogSearchTool(LogQuery{Words: "x"}); err != nil || out != "The log is empty." {
		t.Fatalf("%q %v", out, err)
	}
	logAdd(t, f, "decision", "first", "")
	// A restart cut the next write short, and a line is broken.
	fh, _ := os.OpenFile(f.logPath(), os.O_APPEND|os.O_WRONLY, 0)
	fh.WriteString("not json\n{\"id\":\"E-2\",\"kind\":\"deci")
	fh.Close()
	p, err := f.LogSearch(LogQuery{})
	if err != nil || p.All != 1 {
		t.Fatalf("read: %+v %v", p, err)
	}
	e := logAdd(t, f, "finding", "after the cut", "")
	if e.ID != "E-2" {
		t.Fatalf("id: %s", e.ID)
	}
	p, _ = f.LogSearch(LogQuery{})
	if p.All != 2 || p.Entries[0].Title != "after the cut" {
		t.Fatalf("after: %+v", p)
	}
}

func TestASearchByWordsIsNewestFirst(t *testing.T) {
	f := open(t, project(t, linear, "analyst:spec", "builder:implement"))
	for i := 1; i <= 1000; i++ {
		title := fmt.Sprintf("entry %d", i)
		if i%100 == 0 {
			title += " about Scaling"
		}
		if _, err := f.LogAdd("lead", LogIn{Kind: "finding", Title: title, Why: "w", At: fmt.Sprintf("2026-12-%02dT10:%02d:%02dZ", 1+i/60, i%60, 0)}); err != nil {
			t.Fatal(err)
		}
	}
	p, err := f.LogSearch(LogQuery{Words: "scaling ENTRY", Limit: 3})
	if err != nil || p.Total != 10 || len(p.Entries) != 3 || p.All != 1000 {
		t.Fatalf("%d %d %d %v", p.Total, len(p.Entries), p.All, err)
	}
	if p.Entries[0].Title != "entry 1000 about Scaling" || p.Entries[1].Title != "entry 900 about Scaling" {
		t.Fatalf("order: %+v", p.Entries)
	}
	out, _ := f.LogSearchTool(LogQuery{Words: "scaling"})
	if !strings.HasPrefix(out, "10 entries match, newest first:") || strings.Index(out, "E-1000") > strings.Index(out, "E-900") {
		t.Fatalf("tool: %s", out)
	}
	if out, _ := f.LogSearchTool(LogQuery{Words: "nothing here"}); out != "No entry matches (the log has 1000)." {
		t.Fatalf("none: %s", out)
	}
	if p, _ := f.LogSearch(LogQuery{Kind: "decision"}); p.Total != 0 {
		t.Fatalf("kind: %d", p.Total)
	}
}

func TestOnlyTheLeadAddsWithTheTool(t *testing.T) {
	f := open(t, project(t, linear, "analyst:spec", "builder:implement:1:2"))
	if _, err := f.LogAddTool("builder-1", LogIn{Kind: "decision", Title: "x"}); err == nil || err.Error() != LogLeadOnlyText {
		t.Fatalf("builder: %v", err)
	}
	out, err := f.LogAddTool("lead", LogIn{Kind: "decision", Title: "x"})
	if err != nil || out != "Added E-1 to the decisions log." {
		t.Fatalf("lead: %q %v", out, err)
	}
}

// Every member's prompt has the log section; the Lead's says when to write.
func TestThePromptHasTheDecisionsLog(t *testing.T) {
	f := openTools(t, project(t, linear, "analyst:spec", "builder:implement"))
	f.mu.Lock()
	lead, builder := f.composePrompt(f.member("lead"), f.work), f.composePrompt(f.member("builder"), f.work)
	f.mu.Unlock()
	for name, p := range map[string]string{"lead": lead, "builder": builder} {
		for _, w := range []string{"## The decisions log", "log_search", "Before you plan or build anything an earlier decision touches.", "Before you ask the Lead or the owner something that may be decided already."} {
			if !strings.Contains(p, w) {
				t.Fatalf("%s lacks %q:\n%s", name, w, p)
			}
		}
	}
	for _, w := range []string{"only you write to it, with log_add", "Each decision when it is made", "Each finding at the end of a task", "replaces"} {
		if !strings.Contains(lead, w) {
			t.Fatalf("lead lacks %q", w)
		}
	}
	for name, p := range map[string]string{"lead": lead, "builder": builder} {
		if strings.Contains(p, "log_import") || strings.Contains(strings.ToLower(p), "mission") {
			t.Fatalf("%s's prompt still names the mission store:\n%s", name, p)
		}
	}
	if strings.Contains(builder, "with log_add") || !strings.Contains(builder, `under "For the decisions log:"`) {
		t.Fatalf("builder:\n%s", builder)
	}
}

// The team that works on rig-roll, the templates and the project's own
// instructions name the decisions log; the mission store is gone (T-110).
func TestNoTeamFileNamesTheMissionStore(t *testing.T) {
	gone := regexp.MustCompile(`(?i)\bmx\b|mission store`)
	look := func(p string) {
		if b, _ := os.ReadFile(p); gone.Match(b) {
			t.Errorf("%s still names the mission store: %q", p, gone.Find(b))
		}
	}
	for _, root := range []string{"../../factory", "../../templates"} {
		filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			look(p)
			return nil
		})
	}
	look("../../AGENTS.md")
	look("../../README.md")
}

// openTools opens a team with rig-roll's tools on, as the hub does.
func openTools(t *testing.T, dir string) *Factory {
	t.Helper()
	f, err := Open(Options{ID: "test", Name: "Test", Project: dir, TeamTools: true, Env: func(string) []string { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	return f
}
