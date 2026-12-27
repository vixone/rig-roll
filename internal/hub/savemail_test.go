package hub

import (
	"path/filepath"
	"testing"

	"rigroll/internal/factory"
)

// The messages on their way to members are in a saved team, and come back.
func TestASavedTeamKeepsItsMessages(t *testing.T) {
	h, _, _ := savedTeam(t)
	dir := h.Factory("a").Dir()
	line := `{"seq":1,"mail":[{"id":"W-1","to":"builder","text":"set aside","images":true,"mark":"m-00000001","state":"held"}]}`
	pictures := `[{"type":"image","data":"eA==","mimeType":"image/png"}]`
	write(t, filepath.Join(dir, "mail.json"), line)
	write(t, filepath.Join(dir, "mail", "W-1.json"), pictures)
	file := filepath.Join(t.TempDir(), "mail.rigroll")
	if _, err := h.SaveTeam("a", file, false); err != nil {
		t.Fatal(err)
	}
	h.Close()
	project := filepath.Join(realDir(t), "place")
	if _, err := otherHub(t).RestoreTeam(file, project, false); err != nil {
		t.Fatal(err)
	}
	dir = factory.StateDir(project)
	if got := readFile(t, filepath.Join(dir, "mail.json")); got != line {
		t.Errorf("mail.json holds %q", got)
	}
	if got := readFile(t, filepath.Join(dir, "mail", "W-1.json")); got != pictures {
		t.Errorf("the pictures are %q", got)
	}
}
