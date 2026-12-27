package main

import (
	"context"
	"strings"
	"testing"
)

// git ignores *ledger.json, so a ledger of any other name could be committed.
func TestABookIsALedgerGitIgnores(t *testing.T) {
	t.Chdir("../..") // run works from the repository's root
	for name, ok := range map[string]bool{"wording-ledger.json": true, "wording.json": false, "trial": false} {
		err := run(context.Background(), []string{"-table", "-book", name})
		if ok && err != nil || !ok && (err == nil || !strings.Contains(err.Error(), "ledger.json")) {
			t.Errorf("-book %s: %v", name, err)
		}
	}
}
