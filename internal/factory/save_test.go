package factory

import (
	"slices"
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
