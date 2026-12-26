package pitest

import (
	"testing"
	"time"
)

// Wait polls cond until it is true, and fails the test after 25 seconds,
// saying what it waited for and what each of more says at that moment.
func Wait(t testing.TB, what string, cond func() bool, more ...func() string) {
	t.Helper()
	deadline := time.Now().Add(25 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			for _, m := range more {
				what += "\n" + m()
			}
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
