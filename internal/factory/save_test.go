package factory

import (
	"slices"
	"strings"
	"testing"
)

// The providers a restored team has to be signed in to: its members' and
// those of the fallback rules that are on.
func TestATeamNeedsItsModelProviders(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	n, err := Needs(dir, []byte(`{"members":{"lead":{"model":{"provider":"openai","id":"a"}},"builder":{"model":{"provider":"anthropic","id":"b"}}},
		"config":{"modelFallbacks":[{"model":"anthropic/b","fallback":"google/c"},{"model":"anthropic/d","fallback":"mistral/e","off":true}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"anthropic", "google", "openai"}; !slices.Equal(n.Providers, want) {
		t.Errorf("providers %v, want %v", n.Providers, want)
	}
}

// The owner's words from the phone are refused by a held team, which would
// never answer them, and none are queued.
func TestAHeldTeamTakesNoMessageFromThePhone(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	open(t, dir).Close()
	if _, err := SetHeld(dir, true); err != nil {
		t.Fatal(err)
	}
	f := open(t, dir)
	_, _, err := f.SayOutside("go on", "", "7:1:1", nil)
	if err == nil || !strings.Contains(err.Error(), "rig-roll release test") {
		t.Fatalf("a held team said %v", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.st.LeadQueue) != 0 || len(f.st.OutsideTaken) != 0 {
		t.Errorf("queued %v, taken %v", f.st.LeadQueue, f.st.OutsideTaken)
	}
}
