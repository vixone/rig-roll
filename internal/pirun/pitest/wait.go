package pitest

import (
	"testing"
	"time"
)

// Wait polls cond until it is true, and fails the test after 25 seconds,
// saying what it waited for.
func Wait(t testing.TB, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(25 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
