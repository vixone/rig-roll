package pitest

import (
	"reflect"
	"testing"
	"time"
)

func TestArgsWithoutRunDropsBothForms(t *testing.T) {
	got := argsWithoutRun([]string{"-test.v=true", "-test.run=TestA", "-test.timeout=10m", "--test.run", "TestB", "-test.count=1"})
	want := []string{"-test.v=true", "-test.timeout=10m", "-test.count=1"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestWithoutVerdictKeepsEverythingElse(t *testing.T) {
	in := "--- FAIL: TestA (0.01s)\n    a_test.go:3: PASS is a word here\nFAIL\n"
	want := "--- FAIL: TestA (0.01s)\n    a_test.go:3: PASS is a word here\n"
	if got := string(withoutVerdict([]byte(in))); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got := string(withoutVerdict([]byte("PASS\n"))); got != "" {
		t.Fatalf("got %q, want nothing", got)
	}
}

func TestProcsReadsTheEnvironment(t *testing.T) {
	t.Setenv(procsEnv, "3")
	if procs() != 3 {
		t.Fatalf("procs() = %d, want 3", procs())
	}
	t.Setenv(procsEnv, "none")
	if procs() < 1 {
		t.Fatal("procs() must be at least 1")
	}
}

// On battery the machine has half the test places, rounded up; a number in
// the environment stands as it is.
func TestOnBatteryThereAreHalfThePlaces(t *testing.T) {
	was := onBattery
	t.Cleanup(func() { onBattery = was })
	t.Setenv(slotsEnv, "")
	onBattery = func() bool { return false }
	full := slots()
	onBattery = func() bool { return true }
	if got, want := slots(), (full+1)/2; got != want {
		t.Fatalf("on battery %d places of %d, want %d", got, full, want)
	}
	t.Setenv(slotsEnv, "7")
	if got := slots(); got != 7 {
		t.Fatalf("RIGROLL_TEST_SLOTS=7 on battery gives %d places", got)
	}
}

// No more copies run at once than there are places, whoever asks.
func TestSlotsHoldBackWhatIsOverTheNumber(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv(slotsEnv, "2")
	a, b := takeSlot(), takeSlot()
	got := make(chan func(), 1)
	go func() { got <- takeSlot() }()
	select {
	case <-got:
		t.Fatal("a third place was given while two were held")
	case <-time.After(300 * time.Millisecond):
	}
	a()
	select {
	case c := <-got:
		c()
	case <-time.After(5 * time.Second):
		t.Fatal("the freed place was not given")
	}
	b()
}

// A check's copy gets the place that comes free, though another run asked
// for it earlier.
func TestACheckGetsTheFreedPlaceFirst(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv(slotsEnv, "1")
	held := takeSlot()
	other := make(chan func(), 1)
	go func() { other <- takeSlotAs(false) }()
	time.Sleep(300 * time.Millisecond)
	check := make(chan func(), 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		check <- takeSlotAs(true)
	}()
	time.Sleep(300 * time.Millisecond)
	held()
	select {
	case c := <-check:
		select {
		case <-other:
			t.Fatal("the other run got a place while the check held the only one")
		case <-time.After(300 * time.Millisecond):
		}
		c()
	case o := <-other:
		o()
		t.Fatal("the other run got the freed place before the check")
	case <-time.After(5 * time.Second):
		t.Fatal("the freed place was not given")
	}
	select {
	case o := <-other:
		o()
	case <-time.After(5 * time.Second):
		t.Fatal("the other run never got the place after the check")
	}
	<-done
}
