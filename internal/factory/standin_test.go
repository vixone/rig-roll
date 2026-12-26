package factory

import "testing"

// Stand-ins for calls in the tests of T-346 and T-331, which were written
// before these helpers were merged. Nothing else calls them; T-372 deletes
// this file.

func mergeCard(t *testing.T, f *Factory, id string) *Decision {
	return cardShown(t, f, id, "merge")
}

func prompts(t *testing.T, log, text string) int { return sentWith(t, log, text) }

func retroPrompts(t *testing.T, log string) []string { return promptsMarked(t, log, "· retro]") }
