package testhub

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// seedNotes are the notes a new test hub's members start with, so
// note_list and team_notes have something to show.
var seedNotes = map[string][]string{
	"lead":    {"The owner reads every hand-over; keep them short.", "Tasks about the page go to Builder first."},
	"builder": {"Run go test ./... and go vet ./... before every commit.", "The page lives in internal/web/page.html.", "A long note, to see how the list wraps: " + longText},
	"analyst": {"Plans name files and lines; they never change code."},
}

const longText = "rig-roll keeps notes per role, so every copy of a role reads the same notes; a note is at most a few lines and names files instead of pasting them."

// seedTasks are the tasks a new test hub's team starts with, so the task
// list, the line and the scaling parts of the page have something to show.
var seedTasks = []string{
	"Make the settings window remember its last page",
	"Add a search box to the model list",
	"Show why a role does not grow on Scaling",
	"Write the README section about the test hub",
	LongTask,
}

// LongTask is one word too long for a narrow column, as real tasks have, and
// as long as rig-roll keeps a title.
const LongTask = "TestWhenAMemberMovesMidTurnTheMailboxMustMatchWhatItWasTold"

// laneSeed is a task a new test hub takes to a lane past the plan approval.
// The fake Pi's script works it: each of its rules names the task's title
// and the prompt it answers.
type laneSeed struct {
	title    string // the whole request, short enough to be the title too
	criteria [2]string
	small    bool   // the Lead calls it small: no plan and no review
	file     string // what the build writes
	hold     string // the stage that stays running, if any
	lane     string // where the task ends up
	why      string // part of the board's reason that says it got there
}

// laneSeeds are those tasks, in the order they are given. rig-roll keeps
// one merge card open at a time, so the last one is given only when the
// first one's card is open: then the first is always merged first. Both are
// small, so the held review is the only one and none waits for a Reviewer.
var laneSeeds = []laneSeed{
	{title: "Docs: the README names the check command", criteria: [2]string{"The README names the check command.", "The command runs as it is written there."}, small: true, file: "docs/check.md", lane: "done"},
	{title: "Chat: Send is off while the box is empty", criteria: [2]string{"Send is off in an empty box.", "Send is on after the first letter."}, small: true, hold: "build", lane: "build", why: "is building"},
	{title: "Cards: evidence keeps its line breaks", criteria: [2]string{"A fact with two lines shows two lines.", "HTML in a fact shows as text."}, file: "docs/cards.md", hold: "review", lane: "review", why: "is reviewing"},
	{title: "Top bar: the last page is kept", criteria: [2]string{"A reload opens the page seen last.", "A new browser opens Tasks."}, small: true, file: "docs/top-bar.md", lane: "merging"},
}

// holdMs is how long a held stage runs: a day, longer than any test hub.
const holdMs = 24 * 60 * 60 * 1000

// fakeReply is what the test hub's fake Pi answers to every other message.
const fakeReply = "This is the test hub's fake Pi. No model runs here; it answers every message with this line."

// fakeRule is a rule of the fake Pi's script (internal/pirun/fakepi/fake).
type fakeRule struct {
	Match   string    `json:"match"`
	Reply   string    `json:"reply"`
	DelayMs int       `json:"delayMs,omitempty"`
	Write   *fakeFile `json:"write,omitempty"`
}

type fakeFile struct {
	Path string `json:"path"`
	Text string `json:"text"`
}

// Script is the fake Pi's script: the rules of the lane seeds, then one
// line for everything else.
func Script() []byte {
	var rules []fakeRule
	for _, s := range laneSeeds {
		// Every prompt on a task starts with "# T-n: <title>" and an empty line.
		on := func(start string) string { return s.title + "\n\n" + start }
		stage := func(name string, r fakeRule) {
			r.Match = on(fmt.Sprintf("Stage %q", name))
			if s.hold == name {
				r.DelayMs = holdMs
			}
			rules = append(rules, r)
		}
		size := "normal"
		if s.small {
			size = "small"
		}
		rules = append(rules,
			fakeRule{Match: on("A new task starts"), Reply: fmt.Sprintf("This is %s.\n\nCRITERIA:\n1. %s\n2. %s\nSIZE: %s", size, s.criteria[0], s.criteria[1], size)},
			// The plan card does not apply, so the task goes on by itself.
			fakeRule{Match: on(`The stage "understand"`), Reply: "ASK: no"})
		build := fakeRule{Reply: "Built and committed."}
		if s.file != "" {
			build.Write = &fakeFile{s.file, s.title + ".\n"}
		}
		stage("build", build)
		const marks = "\n\n1: met – seen in the diff\n2: met – tried by hand\nVERDICT: "
		stage("review", fakeRule{Reply: "Read the whole change; nothing is missing." + marks + "ready"})
		rules = append(rules, fakeRule{Match: on("The run of this task is finished."), Reply: "The change is built and does what was asked." + marks + "accept"})
	}
	b, _ := json.MarshalIndent(append(rules, fakeRule{Reply: fakeReply}), "", "  ")
	return b
}

// WriteNotes puts the seed notes into a new project's .rig-roll folder,
// before the hub opens it.
func WriteNotes(project string) error {
	dir := filepath.Join(project, ".rig-roll", "notes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	at := time.Now().UTC().Format(time.RFC3339)
	for member, texts := range seedNotes {
		var ns []map[string]string
		for i, t := range texts {
			ns = append(ns, map[string]string{"id": fmt.Sprintf("N-%d", i+1), "text": t, "at": at})
		}
		b, _ := json.MarshalIndent(ns, "", "  ")
		if err := os.WriteFile(filepath.Join(dir, member+".json"), b, 0o644); err != nil {
			return err
		}
	}
	return writeLog(project)
}

// writeLog fills a new project's decisions log with 200 entries, a day
// apart, so log_search has something to find: a few imported with a source,
// one replaced by a later one, a long one to wrap, one with HTML in it.
func writeLog(project string) error {
	var b bytes.Buffer
	start := time.Now().UTC().Add(-200 * 24 * time.Hour).Truncate(time.Hour)
	topics := []string{"scaling", "the page", "merges", "the Lead's turns", "worktrees", "the decisions log", "notes", "the check"}
	for i := 1; i <= 200; i++ {
		e := map[string]string{
			"id": fmt.Sprintf("E-%d", i), "kind": "decision", "at": start.Add(time.Duration(i) * 24 * time.Hour).Format(time.RFC3339),
			"title": fmt.Sprintf("A rule about %s, number %d", topics[i%len(topics)], i),
			"why":   "The owner chose it after trying the page in person.", "by": "lead", "task": fmt.Sprintf("T-%d", i/2+1),
		}
		if i%3 == 0 {
			e["kind"], e["title"], e["why"] = "finding", fmt.Sprintf("Found while building %s (%d)", topics[i%len(topics)], i), "Seen in the tests: "+longText
		}
		switch {
		case i <= 5:
			e["by"], e["source"] = "import", fmt.Sprintf("mx:mission-test.%d", i)
			delete(e, "task")
		case i == 198:
			e["title"] = "A very long title that goes on and on to see how it wraps inside the settings window: " + longText[:60]
			e["why"] = longText + " " + longText + " a_very_long_word_without_any_space_" + "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
		case i == 199:
			e["title"], e["why"] = "Text is text: <b>not bold</b> <img src=x>", "Agent text goes in as text, never HTML."
		case i == 200:
			e["title"], e["replaces"], e["by"] = "Scaling waits for idle copies before it stops one", "E-196", "owner"
		}
		line, _ := json.Marshal(e)
		b.Write(line)
		b.WriteByte('\n')
	}
	return os.WriteFile(filepath.Join(project, ".rig-roll", "decisions.jsonl"), b.Bytes(), 0o644)
}

// seedAPI talks to a test hub's one team over the page's API.
type seedAPI struct {
	http.Client
	url, team string
	tasks     []string // the tasks without a lane seed
}

func seedAPIAt(url string) (*seedAPI, error) {
	a := &seedAPI{Client: http.Client{Timeout: 5 * time.Second}, url: url, tasks: seedTasks}
	var hub struct {
		Factories []struct{ ID string } `json:"factories"`
	}
	if err := a.call("GET", "/api/hub", nil, &hub); err != nil {
		return nil, err
	}
	if len(hub.Factories) == 0 {
		return nil, fmt.Errorf("the test hub has no team to give tasks to")
	}
	a.team = "/api/f/" + hub.Factories[0].ID
	return a, nil
}

// call sends one request as the owner's page would and reads the answer
// into out, when out is not nil.
func (a *seedAPI) call(method, path string, in, out any) error {
	b, _ := json.Marshal(in)
	req, err := http.NewRequest(method, a.url+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", a.url)
	resp, err := a.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("%s %s was refused (%s)", method, path, resp.Status)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// say gives the Lead a new task and returns its id.
func (a *seedAPI) say(text string) (string, error) {
	var out struct{ Item string }
	if err := a.call("POST", a.team+"/say", map[string]any{"member": "lead", "text": text, "new": true}, &out); err != nil {
		return "", fmt.Errorf("the seed task %q: %w", text, err)
	}
	return out.Item, nil
}

// Seed gives the new team of the hub at url its seed tasks and waits until
// each is in its lane. A test that serves the team itself uses it with
// Script and WriteNotes; it names the few tasks without a lane seed it needs,
// as each one costs time.
func Seed(url string, tasks ...string) error {
	a, err := seedAPIAt(url)
	if err == nil && len(tasks) > 0 {
		a.tasks = tasks
	}
	if err == nil {
		err = a.switchScaling()
	}
	if err == nil {
		err = a.giveTasks()
	}
	if err == nil {
		err = a.giveLanes()
	}
	return err
}

// switchScaling switches Scaling on: the seed tasks run side by side, and a
// new Starter team starts with it off.
func (a *seedAPI) switchScaling() error {
	return a.call("PATCH", a.team+"/config", map[string]any{"scaling": true}, nil)
}

// giveTasks gives the test hub its seed tasks over the page's API, as the
// owner would by writing to the Lead.
func (a *seedAPI) giveTasks() error {
	for _, t := range a.tasks {
		if _, err := a.say(t); err != nil {
			return err
		}
	}
	return nil
}

// seedTimeout is how long the seed tasks may take to reach their lanes, and
// seedPoll how often the board is read meanwhile.
const (
	seedTimeout = 30 * time.Second
	seedPoll    = 50 * time.Millisecond
)

// boardTask is what the seeding reads of a task on the board.
type boardTask struct {
	ID, Title, Lane, Why string
	ForYou               bool
}

// board is every task on the board, by title.
func (a *seedAPI) board() (map[string]boardTask, error) {
	var b struct{ Tasks []boardTask }
	if err := a.call("GET", a.team+"/board", nil, &b); err != nil {
		return nil, err
	}
	m := map[string]boardTask{}
	for _, t := range b.Tasks {
		m[t.Title] = t
	}
	return m, nil
}

// arrived says whether a task is where its seed wants it, and stays there.
func (s laneSeed) arrived(t boardTask) bool {
	return t.Lane == s.lane && strings.Contains(t.Why, s.why) && t.ForYou == (s.lane == "merging" || s.lane == "owner")
}

// wait waits until every one of these seeds has arrived.
func (a *seedAPI) wait(until time.Time, seeds ...laneSeed) error {
	for {
		b, err := a.board()
		if err != nil {
			return err
		}
		var late error
		for _, s := range seeds {
			if t := b[s.title]; !s.arrived(t) {
				late = fmt.Errorf("the seed task %q is in %q (%s), not in %q", s.title, t.Lane, t.Why, s.lane)
				break
			}
		}
		if late == nil || time.Now().After(until) {
			return late
		}
		time.Sleep(seedPoll)
	}
}

// merge answers Yes on a task's merge card.
func (a *seedAPI) merge(task string) error {
	var it struct {
		Decisions []struct{ ID, Kind, Answer string }
	}
	if err := a.call("GET", a.team+"/items/"+task, nil, &it); err != nil {
		return err
	}
	for _, d := range it.Decisions {
		if d.Kind == "merge" && d.Answer == "" {
			return a.call("POST", a.team+"/decisions/"+d.ID, map[string]string{"answer": "yes"}, nil)
		}
	}
	return fmt.Errorf("the seed task %s has no open merge card", task)
}

// giveLanes gives the test hub the lane seeds and waits until each
// is in its lane and the seed tasks wait at their plan cards, so every new
// test hub starts with the same board.
func (a *seedAPI) giveLanes() error {
	until := time.Now().Add(seedTimeout)
	first, last := laneSeeds[0], laneSeeds[len(laneSeeds)-1]
	id, err := a.say(first.title)
	if err != nil {
		return err
	}
	for _, s := range laneSeeds[1 : len(laneSeeds)-1] {
		if _, err := a.say(s.title); err != nil {
			return err
		}
	}
	card := first
	card.lane = "merging"
	if err := a.wait(until, card); err != nil {
		return err
	}
	if _, err := a.say(last.title); err != nil {
		return err
	}
	if err := a.merge(id); err != nil {
		return err
	}
	all := slices.Clone(laneSeeds)
	for _, t := range a.tasks {
		all = append(all, laneSeed{title: t, lane: "owner"})
	}
	return a.wait(until, all...)
}
