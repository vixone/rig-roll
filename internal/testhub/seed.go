package testhub

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// seedNotes are the notes a new test hub's members start with, so the
// Notes lists on the role tabs have something in them.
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
	"Show why a role does not grow on Team size",
	"Write the README section about the test hub",
}

// writeNotes puts the seed notes into a new project's .rig-roll folder,
// before the hub opens it.
func writeNotes(project string) error {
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
// apart, so the Decisions log page has pages to show: a few imported with
// a source, one replaced by a later one, a long one to wrap, one with HTML in it.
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

// seedTasksAt gives the test hub at url its seed tasks over the page's API,
// as the owner would by writing to the Lead.
func seedTasksAt(url string) error {
	c := http.Client{Timeout: 5 * time.Second}
	resp, err := c.Get(url + "/api/hub")
	if err != nil {
		return err
	}
	var hub struct {
		Factories []struct{ ID string } `json:"factories"`
	}
	err = json.NewDecoder(resp.Body).Decode(&hub)
	resp.Body.Close()
	if err != nil || len(hub.Factories) == 0 {
		return fmt.Errorf("the test hub has no team to give tasks to")
	}
	id := hub.Factories[0].ID
	for _, t := range seedTasks {
		b, _ := json.Marshal(map[string]any{"member": "lead", "text": t, "new": true})
		req, _ := http.NewRequest("POST", url+"/api/f/"+id+"/say", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", url)
		resp, err := c.Do(req)
		if err != nil {
			return err
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			return fmt.Errorf("the seed task %q was refused (%s)", t, resp.Status)
		}
	}
	return nil
}
