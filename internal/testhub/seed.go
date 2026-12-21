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
	return nil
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
