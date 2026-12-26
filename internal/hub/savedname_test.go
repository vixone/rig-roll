package hub

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestATeamThatCannotBeSavedIsNotKept(t *testing.T) {
	h, _, _ := twoFactories(t, false)
	reg := filepath.Join(h.opt.Home, "registry.json") // a folder in its place, so the write fails
	if err := os.Remove(reg); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(reg, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	req := CreateRequest{Name: "C", Project: defined(t, false)}
	_, err := h.Create(req)
	if err == nil || !strings.Contains(err.Error(), "The team was not made") || ids(h) != "a b" || len(h.Entries()) != 2 {
		t.Fatal(err, ids(h), h.Entries())
	}
	if err := os.RemoveAll(reg); err != nil {
		t.Fatal(err)
	}
	out, err := h.Create(req)
	if err != nil || out.ID != "c" || ids(h) != "a b c" {
		t.Fatal("the same folder again:", err, ids(h))
	}
}

func TestADamagedSettingsFileIsNotWrittenOver(t *testing.T) {
	home := t.TempDir()
	t.Setenv("RIGROLL_HOME", home)
	p := filepath.Join(home, "settings.json")
	const damaged = `{"strongModel": "a/b",`
	if err := os.WriteFile(p, []byte(damaged), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ strong, review string }{{}, {strong: "c/d"}, {review: "e/f"}} {
		tiers, err := SaveTiers(c.strong, c.review)
		var d *DamagedSettings
		if !errors.As(err, &d) || !strings.Contains(err.Error(), p) || tiers["strong"] != c.strong || tiers["review"] != c.review {
			t.Fatal(c, tiers, err)
		}
		if b, _ := os.ReadFile(p); string(b) != damaged {
			t.Fatalf("written over: %s", b)
		}
	}
}
