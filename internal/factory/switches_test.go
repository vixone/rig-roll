package factory

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"rigroll/internal/ofs"
	"rigroll/internal/pirun/pitest"
)

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func folder(t *testing.T, dir string) *ofs.Factory {
	t.Helper()
	def, err := ofs.Load(DefDir(dir))
	if err != nil {
		t.Fatal(err)
	}
	return def
}

func TestASwitchChangesTheFolderAndNotTheState(t *testing.T) {
	f, dir := held(t, linear, "analyst:spec", "builder:implement")
	state, yaml := filepath.Join(dir, ".rig-roll", "state.json"), filepath.Join(DefDir(dir), "factory.yaml")
	f.Summary() // fills in the sessions, which the next save writes
	f.SaveState()
	was, before := readFile(t, state), readFile(t, yaml)
	yes, no := true, false
	for _, step := range []struct {
		p    ConfigPatch
		want string
	}{
		{ConfigPatch{Route: &no}, "x-rig-roll:\n  smallRoute: false\n"},
		{ConfigPatch{Auto: &yes}, "x-rig-roll:\n  smallRoute: false\n  auto: true\n"},
		{ConfigPatch{Route: &yes}, "x-rig-roll:\n  smallRoute: true\n  auto: true\n"},
		{ConfigPatch{Auto: &no}, "x-rig-roll:\n  smallRoute: true\n  auto: false\n"},
	} {
		if err := f.PatchConfig(step.p); err != nil {
			t.Fatal(err)
		}
		if got := readFile(t, yaml); got != before+step.want {
			t.Fatalf("factory.yaml is:\n%s\nwant the old file and:\n%s", got, step.want)
		}
		if got := readFile(t, state); got != was {
			t.Fatalf("state.json changed:\n%s", got)
		}
		def, sum := folder(t, dir), f.Summary()
		if sum.Route != def.SmallRoute || sum.Auto != def.Auto {
			t.Fatalf("the page says %v %v, the folder %v %v", sum.Route, sum.Auto, def.SmallRoute, def.Auto)
		}
		// Loading the definition again, as every other settings edit
		// does, keeps them.
		if err := f.Reload(); err != nil {
			t.Fatal(err)
		}
		if s := f.Summary(); s.Route != sum.Route || s.Auto != sum.Auto {
			t.Fatal("a reload changed a switch")
		}
	}
	// A folder that cannot take it changes nothing, the other fields
	// included.
	os.WriteFile(yaml, []byte(before+"x-rig-roll:\n  leadRoutes: sometimes\n"), 0o644)
	name := "New"
	if err := f.PatchConfig(ConfigPatch{Auto: &yes, Name: &name}); err == nil || !strings.Contains(err.Error(), "nothing was changed") {
		t.Fatalf("%v", err)
	}
	if s := f.Summary(); s.Auto || s.Name == name {
		t.Fatalf("changed all the same: %+v", s)
	}
}

// A new team starts on what its folder says.
func TestANewTeamTakesItsFoldersSwitches(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	yaml := filepath.Join(DefDir(dir), "factory.yaml")
	text := readFile(t, yaml) + "x-rig-roll:\n  smallRoute: false\n  auto: true\n"
	os.WriteFile(yaml, []byte(text), 0o644)
	f := heldOpen(t, dir)
	if s := f.Summary(); s.Route || !s.Auto {
		t.Fatalf("small route %v, auto %v", s.Route, s.Auto)
	}
	if readFile(t, yaml) != text {
		t.Fatal("the open changed factory.yaml")
	}
}

func TestADefinitionUpdateKeepsTheSwitches(t *testing.T) {
	f, dir := held(t, linear, "analyst:spec", "builder:implement:1:2")
	src := sourceDef(t, dir)
	yes, no := true, false
	if err := ofs.SetSwitches(src, &yes, &no); err != nil {
		t.Fatal(err)
	}
	if err := f.PatchConfig(ConfigPatch{Route: &no, Auto: &yes}); err != nil {
		t.Fatal(err)
	}
	keeps := func(after string) {
		t.Helper()
		if def := folder(t, dir); def.SmallRoute || !def.Auto {
			t.Fatalf("after %s the folder has small route %v, auto %v", after, def.SmallRoute, def.Auto)
		}
		if s := f.Summary(); s.Route || !s.Auto {
			t.Fatalf("after %s the team has small route %v, auto %v", after, s.Route, s.Auto)
		}
	}
	out, err := f.DefinitionUpdate("", true)
	if err != nil || !strings.Contains(out, "Updated Builder") {
		t.Fatalf("%q %v", out, err)
	}
	keeps("the update")
	if _, err := f.DefinitionUndo(); err != nil {
		t.Fatal(err)
	}
	keeps("the undo")
}

// A switch flipped while a stage is added is not lost, nor is the stage.
func TestAFlipAndANewStageKeepBoth(t *testing.T) {
	f, dir := held(t, linear, "analyst:spec", "builder:implement")
	yes := true
	for i := 0; i < 8; i++ {
		on := i%2 == 0
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			if err := f.AddStage("build", fmt.Sprintf("extra-%d", i), "builder", "More."); err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			if err := f.PatchConfig(ConfigPatch{Auto: &on, Route: &yes}); err != nil {
				t.Error(err)
			}
		}()
		wg.Wait()
		def := folder(t, dir)
		if def.Auto != on || f.Summary().Auto != on || len(def.Blueprint.Root.Stages) != 3+i {
			t.Fatalf("round %d: auto %v in the folder, %v in the team, %d stages", i, def.Auto, f.Summary().Auto, len(def.Blueprint.Root.Stages))
		}
	}
}
