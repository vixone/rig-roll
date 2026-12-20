package factory

import (
	"strings"
	"testing"
)

func names(f *Factory) string {
	var n []string
	for _, m := range f.Members() {
		n = append(n, m.Name)
	}
	return strings.Join(n, " ")
}

func TestOwnersOrderIsKeptAndTheLeadStaysFirst(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement", "tester:verify")
	f := open(t, dir)
	if err := f.SetOrder([]string{"lead", "tester", "builder", "analyst"}); err != nil {
		t.Fatal(err)
	}
	if got := names(f); got != "lead tester builder analyst" {
		t.Fatalf("order: %s", got)
	}
	if f.Members()[1].Key != 2 {
		t.Fatalf("key of the second member: %d", f.Members()[1].Key)
	}
	if err := f.SetOrder([]string{"tester", "lead", "builder", "analyst"}); err == nil || !strings.Contains(err.Error(), "Lead") {
		t.Fatalf("the Lead was moved: %v", err)
	}
	if err := f.SetOrder([]string{"lead", "tester", "builder"}); err == nil || !strings.Contains(err.Error(), "every member") {
		t.Fatalf("a short list was taken: %v", err)
	}
	if err := f.SetOrder([]string{"lead", "tester", "builder", "nobody"}); err == nil {
		t.Fatal("a wrong name was taken")
	}
	f.Close()
	f2 := open(t, dir)
	if got := names(f2); got != "lead tester builder analyst" {
		t.Fatalf("after a restart: %s", got)
	}
}
