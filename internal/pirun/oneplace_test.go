package pirun_test

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"
)

// With one test place on the machine, as on two or three processors, a test
// that starts its own test program again (factory's lock test does) must not
// wait for the place its parent holds.
func TestATestStartsItsOwnProgramWithOnePlace(t *testing.T) {
	const name = "TestATestStartsItsOwnProgramWithOnePlace"
	if os.Getenv("RIGROLL_TEST_NESTED") != "" {
		// This run holds the only place.
		if err := exec.Command(os.Args[0], "-test.run=^$").Run(); err != nil {
			t.Fatal(err)
		}
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+name+"$")
	// Its own temp folder has its own places.
	cmd.Env = append(os.Environ(), "RIGROLL_TEST_NESTED=1", "RIGROLL_TEST_PROCS=1",
		"RIGROLL_TEST_SLOTS=1", "RIGROLL_TEST_SHARD=", "TMPDIR="+t.TempDir())
	cmd.WaitDelay = time.Second
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the run did not end: %v\n%s", err, out)
	}
}
