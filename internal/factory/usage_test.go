package factory

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// session writes a session file of the test team: one request of each cost,
// a minute apart, and one failed bash result.
func session(t *testing.T, f *Factory, id string, at time.Time, costs ...float64) {
	t.Helper()
	text := ""
	for i, c := range costs {
		text += fmt.Sprintf(`{"type":"message","id":"a%d","timestamp":%q,"message":{"role":"assistant","content":[],"usage":{"input":100,"cacheRead":900,"output":1,"cost":{"total":%v}}}}`+"\n", i, at.Add(time.Duration(i)*time.Minute).UTC().Format(time.RFC3339), c)
	}
	text += fmt.Sprintf(`{"type":"message","id":"r","timestamp":%q,"message":{"role":"toolResult","toolName":"bash","isError":true,"content":[]}}`+"\n", at.UTC().Format(time.RFC3339))
	dir := filepath.Join(f.dir, "sessions")
	os.MkdirAll(dir, 0o755)
	if err := os.WriteFile(filepath.Join(dir, at.UTC().Format("2006-01-02T15-04-05-000Z")+"_"+id+".jsonl"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func usageTeam(t *testing.T) (*Factory, time.Time) {
	f := open(t, project(t, linear, "analyst:spec", "builder:implement"))
	noon := time.Date(2026, 12, 22, 12, 0, 0, 0, time.Local)
	old := flowNow
	flowNow = func() time.Time { return noon }
	t.Cleanup(func() { flowNow = old })
	session(t, f, f.ID+"-lead", noon.Add(-2*time.Hour), 1, 2)
	session(t, f, f.ID+"-lead.3", noon.Add(-48*time.Hour), 4)
	session(t, f, f.ID+"-builder-T-7", noon.Add(-time.Hour), 8)
	session(t, f, f.ID+"-builder-T-7.1", noon.Add(-30*time.Minute), 16)
	session(t, f, f.ID+"-builder-2", noon.Add(-20*24*time.Hour), 32)
	session(t, f, f.ID+"-gone-T-7", noon.Add(-3*time.Hour), 64)
	return f, noon
}

func TestTheSpendIsWhatTheSessionFilesSay(t *testing.T) {
	f, noon := usageTeam(t)
	for _, c := range []struct {
		period, day string
		spend       float64
		bars        int
	}{{"today", "", 91, 24}, {"7d", "", 95, 3}, {"all", "", 127, 21}, {"all", noon.AddDate(0, 0, -2).Format("2006-01-02"), 4, 24}, {"nonsense", "nonsense", 127, 21}, {"all", "2020-01-01", 0, 24}} {
		p := f.Analytics(c.period, c.day)
		sum := 0.0
		for _, b := range p.Bars {
			for _, v := range b.Seats {
				sum += v
			}
		}
		if p.Spend != c.spend || sum != c.spend || len(p.Bars) != c.bars || p.Read != 6 || p.Total != 6 {
			t.Errorf("%s %s: spend %v, bars %d with %v, read %d of %d", c.period, c.day, p.Spend, len(p.Bars), sum, p.Read, p.Total)
		}
	}
	p := f.Analytics("today", "")
	got := ""
	for _, s := range p.Seats {
		got += fmt.Sprintf("%s=%v ", s.Name, s.Spend)
	}
	if got != "Lead=3 Analyst=0 Builder=24 Other=64 " && got != "Analyst=0 Builder=24 Lead=3 Other=64 " {
		t.Errorf("seats: %s", got)
	}
	if p.Cached != .9 || p.Requests != 5 || len(p.Tools) != 1 || p.Tools[0] != (UsageTool{"bash", 4, 4}) {
		t.Errorf("cached %v, requests %d, tools %+v", p.Cached, p.Requests, p.Tools)
	}
	// The seat that is gone is not known, so neither is its task.
	if len(p.Tasks) != 1 || p.Tasks[0].ID != "T-7" || p.Tasks[0].Spend != 24 {
		t.Errorf("tasks: %+v", p.Tasks)
	}
}

func TestASeatsConversationsNewestFirst(t *testing.T) {
	f, _ := usageTeam(t)
	got := ""
	for _, c := range f.UsageConvs("builder") {
		got += fmt.Sprintf("%s/%s/%d/%v ", c.ID, c.Task, c.N, c.Cost)
	}
	if want := fmt.Sprintf("%[1]s-builder-T-7.1/T-7/1/16 %[1]s-builder-T-7/T-7/0/8 %[1]s-builder-2//0/32 ", f.ID); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if n := len(f.UsageConvs("nobody")); n != 0 {
		t.Errorf("%d conversations of nobody", n)
	}
}

// Flow and Results give the same cost as the Analytics page; a task whose
// files are gone keeps the cost written down with it.
func TestFlowAndResultsUseTheSameCosts(t *testing.T) {
	f, noon := usageTeam(t)
	ended := noon.Add(-10 * time.Minute).UTC().Format(time.RFC3339)
	f.mu.Lock()
	f.items["T-7"] = &Item{ID: "T-7", Kind: "conversation", Result: &Result{Ended: ended, Cost: 99, Merged: true}}
	f.items["T-8"] = &Item{ID: "T-8", Kind: "conversation", Result: &Result{Ended: ended, Cost: 5, Merged: true}}
	f.mu.Unlock()
	if p := f.Flow("today"); p.Spend != 91 || p.PerMerged != 45.5 {
		t.Errorf("flow: %v, %v per task", p.Spend, p.PerMerged)
	}
	if p := f.Analytics("today", ""); p.Merged != 2 || p.PerMerged != 45.5 {
		t.Errorf("analytics: %d merged, %v per task", p.Merged, p.PerMerged)
	}
	if p := f.ResultsPage(0); p.Totals.Cost != 29 {
		t.Errorf("results: %v", p.Totals.Cost)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.items["T-7"].Result.Cost != 99 {
		t.Error("the record on the task was changed")
	}
}
