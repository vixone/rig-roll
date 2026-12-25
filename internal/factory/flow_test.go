package factory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func flowAt(t *testing.T, s string) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func mv(at, task, from, to string) MoveLine {
	return MoveLine{At: at, Task: task, From: from, To: to, Who: "rig-roll"}
}

// flowDay is one day of three tasks: T-1 merged after one send-back,
// T-2 open in Reviewing after one, T-3 with only its first move.
func flowDay() ([]MoveLine, []flowTask) {
	d := "2026-12-20T"
	moves := []MoveLine{
		mv(d+"00:00:00Z", "T-1", "old", LaneWaiting),
		mv(d+"00:00:00Z", "T-2", "old", LaneWaiting),
		mv(d+"00:10:00Z", "T-1", LaneWaiting, LanePlanning),
		mv(d+"00:20:00Z", "T-1", LanePlanning, LaneBuilding),
		mv(d+"01:00:00Z", "T-2", LaneWaiting, LaneBuilding),
		mv(d+"01:20:00Z", "T-1", LaneBuilding, LaneReviewing),
		mv(d+"01:30:00Z", "T-1", LaneReviewing, LaneBuilding),
		mv(d+"02:00:00Z", "T-1", LaneBuilding, LaneReviewing),
		mv(d+"02:00:00Z", "T-2", LaneBuilding, LaneReviewing),
		mv(d+"02:10:00Z", "T-1", LaneReviewing, LaneMerging),
		mv(d+"02:20:00Z", "T-1", LaneMerging, LaneDone),
		mv(d+"03:00:00Z", "T-2", LaneReviewing, LaneBuilding),
		mv(d+"04:00:00Z", "T-2", LaneBuilding, LaneReviewing),
		// A note on the lane is not a move.
		mv(d+"04:30:00Z", "T-2", LaneReviewing, LaneReviewing),
		mv(d+"05:00:00Z", "T-3", "old", LaneWaiting),
	}
	tasks := []flowTask{
		{id: "T-1", title: "One", lane: LaneDone, laneAt: d + "02:20:00Z", ended: d + "02:20:00Z", seconds: 8400, cost: 3, merged: true, checked: true, checkOK: true, checkAt: d + "02:15:00Z"},
		{id: "T-2", title: "Two", lane: LaneReviewing, laneAt: d + "04:00:00Z", checked: true, checkAt: d + "03:50:00Z"},
		{id: "T-3", title: "Three", lane: LaneWaiting, laneAt: d + "05:00:00Z"},
	}
	return moves, tasks
}

func laneRow(t *testing.T, p FlowPage, lane string) FlowLane {
	t.Helper()
	for _, r := range p.Lanes {
		if r.LaneID == lane {
			return r
		}
	}
	t.Fatalf("no row for %s in %+v", lane, p.Lanes)
	return FlowLane{}
}

func TestFlowGivesTheLaneTableTilesAndSendBacks(t *testing.T) {
	moves, tasks := flowDay()
	p := flowOf(testLanes, FlowAll, flowAt(t, "2026-12-20T06:00:00Z"), moves, tasks)

	if len(p.Lanes) != 8 {
		t.Fatalf("lanes: %d rows, want 8 (no Done or Stopped): %+v", len(p.Lanes), p.Lanes)
	}
	want := map[string]FlowLane{
		LaneWaiting:   {Now: 1, Oldest: "T-3", OldestS: 3600, Stays: 2, Median: 600, Under90: 3600, Total: 7800},
		LanePlanning:  {Stays: 1, Median: 600, Under90: 600, Total: 600},
		LaneBuilding:  {Stays: 4, Median: 3600, Under90: 3600, Total: 12600},
		LaneReviewing: {Now: 1, Oldest: "T-2", OldestS: 7200, Stays: 3, Median: 600, Under90: 3600, Total: 12000},
		LaneMerging:   {Stays: 1, Median: 600, Under90: 600, Total: 600},
		LaneOwner:     {},
	}
	for lane, w := range want {
		got := laneRow(t, p, lane)
		w.LaneID, w.Name = lane, LaneName(lane)
		if got != w {
			t.Errorf("%s: %+v, want %+v", lane, got, w)
		}
	}
	if p.Amber != LaneBuilding {
		t.Errorf("amber %q, want building (largest total)", p.Amber)
	}
	if p.Merged != 1 || p.Ended != 1 || p.ToMerge != 8400 || p.PerMerged != 3 || p.MergedEver != 1 {
		t.Errorf("tiles: %+v", p)
	}
	// T-1: Planning 600 + Building 5400 + Reviewing 1200 of 8400 seconds.
	if p.WorkShare != 0.857 {
		t.Errorf("work share %v, want 0.857", p.WorkShare)
	}
	if len(p.SentBack) != 2 {
		t.Fatalf("sent back: %+v", p.SentBack)
	}
	if b := p.SentBack[0]; b.Kind != "verdict" || b.Count != 2 || b.Worst != "T-1" || b.Times != 1 {
		t.Errorf("verdict sent back: %+v", b)
	}
	if b := p.SentBack[1]; b.Kind != "clash" || b.Count != 0 || b.Worst != "" {
		t.Errorf("clash sent back: %+v", b)
	}
	if p.CheckFailed != 1 {
		t.Errorf("check failed %d, want 1", p.CheckFailed)
	}
	if len(p.Longest) != 2 || p.Longest[0].ID != "T-2" || p.Longest[0].Seconds != 7200 || p.Longest[1].ID != "T-3" || p.Longest[0].Title != "Two" {
		t.Errorf("standing longest: %+v", p.Longest)
	}
}

func TestFlowNamesTheTaskSentBackMost(t *testing.T) {
	moves, tasks := flowDay()
	moves = append(moves,
		mv("2026-12-20T05:10:00Z", "T-2", LaneReviewing, LaneBuilding),
		mv("2026-12-20T05:20:00Z", "T-2", LaneBuilding, LaneMerging),
		mv("2026-12-20T05:30:00Z", "T-2", LaneMerging, LaneBuilding))
	moves[len(moves)-1].Why = "Fixing a clash with hub in a.go."
	p := flowOf(testLanes, FlowAll, flowAt(t, "2026-12-20T06:00:00Z"), moves, tasks)
	if b := p.SentBack[0]; b.Count != 3 || b.Worst != "T-2" || b.Times != 2 {
		t.Errorf("verdict sent back: %+v", b)
	}
	if b := p.SentBack[1]; b.Count != 1 || b.Worst != "T-2" || b.Times != 1 {
		t.Errorf("clash sent back: %+v", b)
	}
}

func TestFlowPeriodsKeepOnlyTheTimeInside(t *testing.T) {
	at := flowAt(t, "2026-12-20T06:00:00Z")
	moves, tasks := flowDay()
	// T-0 merged three weeks ago; T-4 has waited on the owner for ten days.
	moves = append(moves,
		mv("2026-12-01T00:00:00Z", "T-0", "old", LaneBuilding),
		mv("2026-12-01T01:00:00Z", "T-0", LaneBuilding, LaneReviewing),
		mv("2026-12-01T01:10:00Z", "T-0", LaneReviewing, LaneBuilding),
		mv("2026-12-01T02:00:00Z", "T-0", LaneBuilding, LaneDone),
		mv("2026-12-10T06:00:00Z", "T-4", "old", LaneOwner))
	tasks = append(tasks,
		flowTask{id: "T-0", lane: LaneDone, ended: "2026-12-01T02:00:00Z", seconds: 7200, cost: 5, merged: true},
		flowTask{id: "T-4", lane: LaneOwner, laneAt: "2026-12-10T06:00:00Z"})

	all := flowOf(testLanes, FlowAll, at, moves, tasks)
	week := flowOf(testLanes, FlowWeek, at, moves, tasks)
	if all.Merged != 2 || week.Merged != 1 || all.MergedEver != 2 || week.MergedEver != 2 {
		t.Errorf("merged: all %d, 7d %d (ever %d %d)", all.Merged, week.Merged, all.MergedEver, week.MergedEver)
	}
	if got := laneRow(t, all, LaneOwner).Total; got != 10*86400 {
		t.Errorf("owner total all %v", got)
	}
	if got := laneRow(t, week, LaneOwner).Total; got != 7*86400 {
		t.Errorf("owner total 7d %v, want only the seven days inside", got)
	}
	if all.Amber != LaneOwner || laneRow(t, week, LaneBuilding).Total != 12600 || laneRow(t, all, LaneBuilding).Total != 12600+3000+3600 {
		t.Errorf("building: all %+v, 7d %+v", laneRow(t, all, LaneBuilding), laneRow(t, week, LaneBuilding))
	}
	if laneRow(t, week, LaneBuilding).Stays != 4 || laneRow(t, all, LaneBuilding).Stays != 6 {
		t.Errorf("stays: 7d %d, all %d", laneRow(t, week, LaneBuilding).Stays, laneRow(t, all, LaneBuilding).Stays)
	}
	if all.SentBack[0].Count != 3 || week.SentBack[0].Count != 2 {
		t.Errorf("sent back: all %d, 7d %d", all.SentBack[0].Count, week.SentBack[0].Count)
	}
	if week.Since != "2026-12-13T06:00:00Z" || all.Since != "" {
		t.Errorf("since: 7d %q, all %q", week.Since, all.Since)
	}
	// Now and the tasks standing longest do not depend on the period.
	if laneRow(t, week, LaneOwner).Now != 1 || week.Longest[0].ID != "T-4" {
		t.Errorf("now: %+v %+v", laneRow(t, week, LaneOwner), week.Longest)
	}

	// Today starts at midnight here.
	since := flowSince(FlowToday, at)
	if at.Sub(since) < time.Hour {
		at = at.Add(2 * time.Hour)
		since = flowSince(FlowToday, at)
	}
	stamp := func(d time.Duration) string { return since.Add(d).UTC().Format(time.RFC3339) }
	today := []MoveLine{mv(stamp(-time.Hour), "T-5", "old", LaneMerging), mv(stamp(time.Minute), "T-5", LaneMerging, LaneDone)}
	tt := []flowTask{{id: "T-5", lane: LaneDone, ended: stamp(time.Minute), seconds: 3660, merged: true}}
	p := flowOf(testLanes, FlowToday, at, today, tt)
	if r := laneRow(t, p, LaneMerging); r.Total != 60 || r.Stays != 1 || r.Median != 3660 || p.Merged != 1 {
		t.Errorf("today: %+v merged %d", r, p.Merged)
	}
	if p := flowOf(testLanes, FlowToday, at, today, nil); p.Merged != 0 {
		t.Errorf("no task files: merged %d", p.Merged)
	}
}

func TestFlowOfNothingIsEmptyNotBroken(t *testing.T) {
	p := flowOf(testLanes, FlowAll, time.Now(), nil, nil)
	if len(p.Lanes) != 8 || p.Amber != "" || len(p.SentBack) != 2 || p.Longest == nil || p.Seats == nil || p.WorkShare != 0 || p.PerMerged != 0 {
		t.Fatalf("empty flow: %+v", p)
	}
	for _, r := range p.Lanes {
		if r.Total != 0 || r.Median != 0 || r.Now != 0 {
			t.Fatalf("row: %+v", r)
		}
	}
	for _, bad := range []string{"", "week", "TODAY"} {
		if FlowPeriod(bad) != FlowAll {
			t.Errorf("period %q gives %q", bad, FlowPeriod(bad))
		}
	}
}

func TestFlowReadsTheMovesLogAndTheSeats(t *testing.T) {
	f := open(t, project(t, linear, "analyst:spec", "builder:implement"))
	if p := f.Flow("all"); p.Amber != "" || len(p.Lanes) != 7 { // linear has two stages
		t.Fatalf("no moves log: %+v", p)
	}
	at := time.Now().UTC().Truncate(time.Second)
	stamp := func(d time.Duration) string { return at.Add(d).Format(time.RFC3339) }
	var b strings.Builder
	for _, l := range []MoveLine{
		mv(stamp(-3*time.Hour), "T-7", "old", LaneWaiting),
		mv(stamp(-2*time.Hour), "T-7", LaneWaiting, LaneBuilding),
		// Refused moves did not happen.
		{At: stamp(-90 * time.Minute), Task: "T-7", From: LaneBuilding, To: LaneMerging, Refused: true},
	} {
		j, _ := json.Marshal(l)
		b.Write(j)
		b.WriteByte('\n')
	}
	b.WriteString(`{"at":"cut`) // a last line cut by a crash
	os.MkdirAll(filepath.Join(f.Dir(), "logs"), 0o755)
	if err := os.WriteFile(f.movesPath(now()), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.items["T-7"] = &Item{ID: "T-7", Kind: "conversation", Title: "Seven", State: "open", Lane: LaneBuilding, LaneAt: stamp(-2 * time.Hour)}
	f.st.Members["builder"] = &MemberState{Cost: 10}
	f.st.Members["lead"] = &MemberState{Cost: 4}
	f.mu.Unlock()

	p := f.Flow("nonsense")
	if p.Period != FlowAll || p.Amber != LaneBuilding {
		t.Fatalf("period %q amber %q", p.Period, p.Amber)
	}
	if r := laneRow(t, p, LaneBuilding); r.Now != 1 || r.Oldest != "T-7" || r.Total < 7200 || r.Stays != 0 {
		t.Errorf("building: %+v", r)
	}
	if r := laneRow(t, p, LaneMerging); r.Total != 0 {
		t.Errorf("a refused move counted: %+v", r)
	}
	if len(p.Seats) != 2 || p.Seats[0].Seat != "builder" || p.Seats[0].Cost != 10 || p.Seats[1].Name == "" || p.SeatsPeriod != "all time" {
		t.Errorf("seats: %+v", p.Seats)
	}
}
