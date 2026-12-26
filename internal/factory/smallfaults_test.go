package factory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rigroll/internal/pirun/pitest"
)

// A Pi that ended in the middle of a turn does not make a later turn from a
// chat count as cut: it still goes on in a fresh session. The member waits for
// an answer of the owner's, so rig-roll keeps it and starts no other.
func TestAChatTurnAfterAnEndedPiGoesOnInAFreshSession(t *testing.T) {
	dir := project(t, buildOnly, "builder:implement")
	stage, g := pitest.NewGate(t), pitest.NewGate(t)
	log := pitest.Use(t,
		pitest.Rule{Match: "break now", Exit: true, Once: true},
		pitest.Rule{Match: freshWords, Reply: "All said."},
		pitest.Rule{Match: midStageMark, Reply: "NOTE: half said."},
		stepRule("long words", g),
		pitest.Rule{Match: `Stage "build"`, Reply: "Asked.", Until: stage.File})
	f := open(t, dir)
	f.Say("lead", "Make alpha", "")
	waitFor(t, "the stage", func() bool { return len(sentAs(log, "prompt", `Stage \"build\"`)) == 1 })
	if _, err := f.AskOwner("builder", "Which?", nil, ""); err != nil {
		t.Fatal(err)
	}
	stage.Open()
	settled(t, f, "builder")
	if _, err := f.Say("builder-1", "break now", ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the Pi to end", func() bool {
		return len(sentAs(log, "prompt", "break now")) == 1 && f.Member("builder").running() == nil
	})
	settled(t, f, "builder")
	if _, err := f.Say("builder-1", "long words", ""); err != nil {
		t.Fatal(err)
	}
	inTool(t, f, "builder")
	if err := f.FreshStart("builder"); err != nil {
		t.Fatal(err)
	}
	steered(t, log)
	g.Open()
	waitFor(t, "the answer", func() bool { return hasEvent(f, "NOTE: half said.") })
	settled(t, f, "builder")
	if got := sentAs(log, "prompt", freshWords); len(got) != 1 || !strings.Contains(got[0], "long words") {
		t.Fatalf("the request again: %v", got)
	}
}

// The hour a model comes back at is told in the owner's time zone.
func TestTheModelComesBackInTheOwnersTime(t *testing.T) {
	f, _ := fallbackTeam(t)
	now := setClock(t, time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC))
	f.SeenZone("Pacific/Kiritimati") // 14 hours ahead of UTC
	f.LimitSeen("analyst", atUse(t, 0.95, now.Add(2*time.Hour)))
	if _, _, err := f.Member("analyst").ask("A job"); err != nil {
		t.Fatal(err)
	}
	want := "Analyst now runs on Opus 5.5: Fable 5.2 is at 95% of its limit, back at 16:00."
	if !hasEvent(f, want) {
		t.Fatalf("no line %q in %v", want, notes(f))
	}
}

// An update that changes no tools says nothing about tools.
func TestAnUpdateOfAPromptSaysNothingAboutTools(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	src := filepath.Join(dir, "factory")
	if err := os.CopyFS(src, os.DirFS(DefDir(dir))); err != nil {
		t.Fatal(err)
	}
	md := filepath.Join(src, "workers", "builder", "worker.md")
	b, err := os.ReadFile(md)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(md, append(b, "\nA new line of the prompt.\n"...), 0o644)
	f := open(t, dir)
	out, err := f.DefinitionUpdate("", true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Updated Builder") || strings.Contains(out, "Tools:") || strings.Contains(out, "browser") {
		t.Fatalf("result:\n%s", out)
	}
}

// An idle wait of two and a half minutes is not rounded to three.
func TestAnIdleWaitIsSaidAsItWasSet(t *testing.T) {
	pinned := sRole("builder", 1, 2, 0, false)
	pinned.Pin = &ScalePin{N: 2, By: "lead", At: t0}
	for wait, want := range map[time.Duration]string{
		150 * time.Second: "2.5 minutes",
		100 * time.Second: "1.67 minutes",
		60 * time.Second:  "1 minute",
		30 * time.Second:  "30 seconds",
	} {
		for _, r := range []ScaleRole{sRole("builder", 1, 2, 0, false, false), pinned} {
			in := input(t0.Add(wait), r)
			in.IdleWait = wait
			if got := says(Scale(in)); !strings.Contains(got, "for "+want+".") {
				t.Errorf("%v: %q lacks %q", wait, got, want)
			}
		}
	}
}
