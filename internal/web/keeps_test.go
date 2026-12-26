package web

import (
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/hub"
)

// In Docker the line refuses a folder that is not kept, and Browse still
// walks through it, so that a kept folder can be reached from anywhere.
func TestARefusedFolderCanStillBeLookedInto(t *testing.T) {
	kept := filepath.Join(t.TempDir(), "projects")
	h, err := hub.New(hub.Options{Home: t.TempDir(), Keeps: []string{kept}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	e := serve(t, &Server{Hub: h, Token: "secret"})

	above := filepath.Dir(kept)
	got := e.folders(above, true)
	if got.State != "bad" || got.Error != "" || got.At != above {
		t.Fatalf("%+v", got)
	}
	if got := e.folders(above, false); !strings.Contains(got.Error, "must be under "+kept) {
		t.Fatalf("%+v", got)
	}
	if got := e.folders(filepath.Join(kept, "app"), false); got.State != "new" {
		t.Fatalf("%+v", got)
	}
}
