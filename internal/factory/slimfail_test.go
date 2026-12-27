package factory

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// A Yes to prompt cuts answers with the reason when one member's file cannot
// be written, and makes the others.
func TestAYesSaysWhichPromptCouldNotBeWritten(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("a read-only folder stops no write here")
	}
	dir := slimProject(t)
	pitest.Use(t, pitest.Rule{Match: retroMatch, Reply: slimReply(`{"builder": {"cut": [` + cut("rules", rule1, "") + `]}, "lead": {"cut": [` + cut("does", answer2, "") + `]}}`)})
	f := open(t, dir)
	f.RetroNow()
	slimmed(t, f, 1)
	d := cutsDecision(t, f)
	folder := filepath.Join(DefDir(dir), "workers", "builder")
	if err := os.Chmod(folder, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(folder, 0o755) })
	if err := f.Answer(d.ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	got := decisionNow(f, d.ID).Result
	if !strings.Contains(got, "Builder: nothing changed, because ") || strings.Contains(got, "Written as the card shows") {
		t.Errorf("result %q", got)
	}
	if !strings.Contains(prompt(t, f, "builder"), rule1) || strings.Contains(prompt(t, f, "lead"), answer2) {
		t.Error("the Builder's cut was made, or the Lead's was not")
	}
}
