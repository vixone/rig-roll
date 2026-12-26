package hub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func ids(h *Hub) string {
	var out []string
	for _, f := range h.Overview().Factories {
		out = append(out, f.ID)
	}
	return strings.Join(out, " ")
}

func TestTwoFactoriesSwapPlacesAndKeepThem(t *testing.T) {
	h, _, _ := twoFactories(t, false)
	add := func(name string) {
		t.Helper()
		if _, err := h.Create(CreateRequest{Name: name, Project: defined(t, false)}); err != nil {
			t.Fatal(err)
		}
	}
	add("C")
	add("D")
	seq := h.Seq()
	if err := h.SwapFactories("a", "c"); err != nil {
		t.Fatal(err)
	}
	if got := ids(h); got != "c b a d" || h.Seq() == seq {
		t.Fatal(got, h.Seq() == seq)
	}
	again, err := New(Options{Home: h.opt.Home})
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	var kept []string
	for _, e := range again.Entries() {
		kept = append(kept, e.ID)
	}
	if got := strings.Join(kept, " "); got != "c b a d" {
		t.Fatal("after a restart:", got)
	}
	add("E")
	if got := ids(h); got != "c b a d e" {
		t.Fatal("a new team:", got)
	}
	for _, bad := range [][2]string{{"a", "a"}, {"a", "gone"}, {"", "b"}} {
		if err := h.SwapFactories(bad[0], bad[1]); err == nil {
			t.Error("swapped", bad)
		}
	}
	reg := filepath.Join(h.opt.Home, "registry.json") // a folder in its place, so the write fails
	if err := os.Remove(reg); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(reg, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := h.SwapFactories("a", "b"); err == nil || ids(h) != "c b a d e" {
		t.Fatal("a swap that could not be saved:", err, ids(h))
	}
}
