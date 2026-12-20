package web

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentToolsNeedTheMembersOwnToken(t *testing.T) {
	e := start(t)
	id := e.create("Tools")
	call := func(member, token string) (*http.Response, []byte) {
		return e.do("POST", "/api/agent/note_add", "", map[string]string{"text": "Build with make."},
			map[string]string{"Authorization": "Bearer " + token, "X-Rigroll-Factory": id, "X-Rigroll-Member": member})
	}
	if resp, _ := call("builder", ""); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no token: %d", resp.StatusCode)
	}
	if resp, _ := call("builder", e.hub.AgentToken(id, "reviewer")); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("another member's token: %d", resp.StatusCode)
	}
	resp, b := call("builder", e.hub.AgentToken(id, "builder"))
	if resp.StatusCode != 200 || !strings.Contains(string(b), "N-1") {
		t.Fatalf("own token: %d %s", resp.StatusCode, b)
	}
	// The page sees the note, and only the page can remove it.
	resp, b = e.do("GET", "/api/f/"+id+"/members/builder/notes", "", nil, nil)
	var notes []struct{ ID, Text string }
	json.Unmarshal(b, &notes)
	if len(notes) != 1 || notes[0].Text != "Build with make." {
		t.Fatalf("notes: %s", b)
	}
	if resp, _ := e.do("DELETE", "/api/f/"+id+"/members/builder/notes/N-1", "", nil, nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("removal without Origin: %d", resp.StatusCode)
	}
	if resp, _ := e.do("DELETE", "/api/f/"+id+"/members/builder/notes/N-1", e.origin(), nil, nil); resp.StatusCode != 200 {
		t.Fatalf("removal: %d", resp.StatusCode)
	}
	// Another host is still refused, token or not.
	req, _ := http.NewRequest("POST", e.ts.URL+"/api/agent/note_list", strings.NewReader("{}"))
	req.Host = "evil.example"
	req.Header.Set("Authorization", "Bearer "+e.hub.AgentToken(id, "builder"))
	req.Header.Set("X-Rigroll-Factory", id)
	req.Header.Set("X-Rigroll-Member", "builder")
	r2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r2.Body.Close()
	if r2.StatusCode != http.StatusForbidden {
		t.Fatalf("another host: %d", r2.StatusCode)
	}
}

func TestRevealOnlyInsideTheProject(t *testing.T) {
	e := start(t)
	id := e.create("Reveal")
	outside := filepath.Join(t.TempDir(), "x.txt")
	os.WriteFile(outside, []byte("x"), 0o644)
	resp, b := e.do("POST", "/api/f/"+id+"/reveal", e.origin(), map[string]string{"path": outside}, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("outside: %d %s", resp.StatusCode, b)
	}
}

func TestUploadKeepsTheFileInTheFactory(t *testing.T) {
	e := start(t)
	id := e.create("Upload")
	req, _ := http.NewRequest("POST", e.ts.URL+"/api/f/"+id+"/uploads?name=shot.png", strings.NewReader("PNGDATA"))
	req.Header.Set("Origin", e.origin())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var out struct{ Path string }
	json.NewDecoder(resp.Body).Decode(&out)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(out.Path, filepath.Join(".rig-roll", "uploads")) {
		t.Fatalf("upload: %d %q", resp.StatusCode, out.Path)
	}
	if b, _ := os.ReadFile(out.Path); string(b) != "PNGDATA" {
		t.Fatalf("stored %q", b)
	}
}
