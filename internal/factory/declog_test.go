package factory

import (
	"fmt"
	"os"
	"path/filepath"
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
	if _, err := f.LogImport("builder"); err == nil || !strings.Contains(err.Error(), "Only the Lead") {
		t.Fatalf("builder import: %v", err)
	}
	out, err := f.LogAddTool("lead", LogIn{Kind: "decision", Title: "x"})
	if err != nil || out != "Added E-1 to the decisions log." {
		t.Fatalf("lead: %q %v", out, err)
	}
}

// fakeMxChildren puts a fake mx in MX_BIN whose children --json is kids.
func fakeMxChildren(t *testing.T, kids string) {
	t.Helper()
	fakeMx(t, true)
	dir := t.TempDir()
	js := filepath.Join(dir, "kids.json")
	os.WriteFile(js, []byte(kids), 0o644)
	script := "#!/bin/sh\nif [ \"$1\" = children ]; then cat '" + js + "'; exit 0; fi\nif [ \"$1\" = show ]; then echo \"○ $2 · Test mission   [● P2 · OPEN]\"; fi\n"
	bin := filepath.Join(dir, "mx")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MX_BIN", bin)
}

func TestTheImportTakesTheMissionsDecisionsAndFindings(t *testing.T) {
	kid := func(n int, title, status, closed string) string {
		return fmt.Sprintf(`{"id":"mission-test.%d","title":%q,"description":"why %d","status":%q,"issue_type":"task","created_at":"2026-12-01T09:00:00Z","closed_at":%q}`, n, title, n, status, closed)
	}
	fakeMxChildren(t, "["+strings.Join([]string{
		kid(1, "[decision] Third", "closed", "2026-12-20T10:00:00Z"),
		kid(2, "[finding] First", "closed", "2026-12-18T10:00:00Z"),
		kid(3, "[action] Left out", "closed", "2026-12-18T11:00:00Z"),
		kid(4, "[question] Left out too", "closed", "2026-12-18T12:00:00Z"),
		kid(5, "[decision] Second", "closed", "2026-12-19T10:00:00Z"),
		kid(6, "[decision] Still open", "open", ""),
		kid(7, "[Finding] Fifth", "closed", "2026-12-22T10:00:00Z"),
		kid(8, "[decision] Fourth", "closed", "2026-12-21T10:00:00Z"),
	}, ",")+"]")
	f := openTools(t, project(t, linear, "analyst:spec", "builder:implement"))
	if _, err := f.LogImport("lead"); err == nil || !strings.Contains(err.Error(), "No mission is in focus") {
		t.Fatalf("no mission: %v", err)
	}
	if err := setMission(t, f, "mission-test"); err != nil {
		t.Fatal(err)
	}
	out, err := f.LogImport("lead")
	if err != nil || out != "Imported 5 entries from mission-test, skipped 0 already in the log." {
		t.Fatalf("%q %v", out, err)
	}
	p, _ := f.LogSearch(LogQuery{})
	var got []string
	for i := len(p.Entries) - 1; i >= 0; i-- {
		e := p.Entries[i]
		got = append(got, e.ID+" "+e.Kind+" "+e.At[:10]+" "+e.Title+" "+e.Source+" "+e.By)
	}
	want := []string{
		"E-1 finding 2026-12-18 First mx:mission-test.2 import",
		"E-2 decision 2026-12-19 Second mx:mission-test.5 import",
		"E-3 decision 2026-12-20 Third mx:mission-test.1 import",
		"E-4 decision 2026-12-21 Fourth mx:mission-test.8 import",
		"E-5 finding 2026-12-22 Fifth mx:mission-test.7 import",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got:\n%s", strings.Join(got, "\n"))
	}
	if p.Entries[0].Why != "why 7" {
		t.Fatalf("why: %q", p.Entries[0].Why)
	}
	out, err = f.LogImport("lead")
	if err != nil || out != "Imported 0 entries from mission-test, skipped 5 already in the log." {
		t.Fatalf("again: %q %v", out, err)
	}
	if p, _ := f.LogSearch(LogQuery{}); p.All != 5 {
		t.Fatalf("after the second run: %d", p.All)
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
	if strings.Contains(lead, "log_import") {
		t.Fatal("log_import without a mission")
	}
	if strings.Contains(builder, "with log_add") || !strings.Contains(builder, `under "For the decisions log:"`) {
		t.Fatalf("builder:\n%s", builder)
	}
}

// Hand-overs name the decisions log, not the mission store, in the team
// that works on rig-roll and in the templates.
func TestNoHandOverSaysForTheMissionStore(t *testing.T) {
	for _, root := range []string{"../../factory", "../../templates"} {
		filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			if b, _ := os.ReadFile(p); strings.Contains(string(b), "For the mission store") {
				t.Errorf("%s says \"For the mission store\"", p)
			}
			return nil
		})
	}
	if strings.Contains(MxReadOnlyText, "For the mission store") {
		t.Error("MxReadOnlyText")
	}
}
