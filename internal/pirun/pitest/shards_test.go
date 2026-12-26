package pitest

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"
)

func TestMain(m *testing.M) { Main(m) }

func TestArgsWithoutRunDropsBothForms(t *testing.T) {
	got := argsWithout([]string{"-test.v=true", "-test.run=TestA", "-test.timeout=10m", "--test.run", "TestB", "-test.testlogfile=/x/testlog.txt", "-test.count=1"}, "test.run", "test.testlogfile")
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
	inTurn(t, []int{rankMember, rankOwner, rankCheck}, []int{2, 1, 0})
}

// The owner's own run goes before a member's, and of two runs of one kind
// the one that has waited longer.
func TestTheLineIsByKindAndThenByWait(t *testing.T) {
	inTurn(t, []int{rankMember, rankMember, rankOwner, rankOwner}, []int{2, 3, 0, 1})
}

// inTurn holds the only place, lets these callers ask for it one after
// another, and wants them served in this order.
func inTurn(t *testing.T, ranks, want []int) {
	t.Helper()
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv(slotsEnv, "1")
	held := takeSlot()
	got := make(chan int, len(ranks))
	next := make(chan struct{})
	for i, r := range ranks {
		go func() {
			release := takeSlotAs(r)
			got <- i
			<-next
			release()
		}()
		inLine(t, i+1) // before the next asks
	}
	held()
	for _, w := range want {
		select {
		case i := <-got:
			if i != w {
				t.Fatalf("caller %d got the place, want caller %d: the order is %v", i, w, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("caller %d never got the place", w)
		}
		select {
		case i := <-got:
			t.Fatalf("caller %d got a place while the only one was held", i)
		case <-time.After(150 * time.Millisecond):
		}
		next <- struct{}{}
	}
}

// inLine waits until this many callers stand in the line.
func inLine(t *testing.T, n int) {
	t.Helper()
	queue := filepath.Join(os.TempDir(), "rigroll-test-slots", "line")
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		e, _ := os.ReadDir(queue)
		if len(e) == n {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("%d callers in the line, want %d", len(e), n)
		}
	}
}

// A ticket left by a run that was killed holds nobody up.
func TestATicketOfAKilledRunIsPassedOver(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv(slotsEnv, "1")
	queue := filepath.Join(os.TempDir(), "rigroll-test-slots", "line")
	if err := os.MkdirAll(queue, 0o700); err != nil {
		t.Fatal(err)
	}
	dead := filepath.Join(queue, "0-00000000000000000001-1-1")
	if err := os.WriteFile(dead, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	got := make(chan func(), 1)
	go func() { got <- takeSlotAs(rankMember) }()
	select {
	case release := <-got:
		release()
	case <-time.After(5 * time.Second):
		t.Fatal("the place was not given past a dead ticket")
	}
	if _, err := os.Stat(dead); err == nil {
		t.Fatal("the dead ticket is still in the line")
	}
}

// Tests without a time run first, then the longest. A batch is about
// batchSeconds of tests, and a long test has one to itself.
func TestBatchesAreLongestFirstAndShort(t *testing.T) {
	secs := map[string]float64{"TestLong": 9, "TestMid": 2, "TestA": 0.5, "TestB": 0.4, "TestC": 0.3}
	got := batches([]string{"TestA", "TestNew", "TestB", "TestLong", "TestC", "TestMid"}, secs)
	want := [][]string{{"TestNew"}, {"TestLong"}, {"TestMid", "TestA", "TestB"}, {"TestC"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	var many []string
	for i := 0; i < 2*batchMost+1; i++ {
		many = append(many, "Test"+strconv.Itoa(i))
		secs[many[i]] = 0.001
	}
	if got := batches(many, secs); len(got) != 3 || len(got[0]) != batchMost {
		t.Fatalf("%d tests of a millisecond made %d batches, the first of %d", len(many), len(got), len(got[0]))
	}
}

// go test reads one log of what the tests read. The copies' logs go into
// it: a line once, and a log with a change of folder whole.
func TestTheCopiesLogsOfWhatTheyReadBecomeOne(t *testing.T) {
	dir := t.TempDir()
	in := inputs{file: filepath.Join(dir, "testlog.txt"), home: "/pkg", seen: map[string]bool{}}
	for i, text := range []string{
		"# test log\ngetenv HOME\nopen testdata/a.json\n",
		"# test log\ngetenv HOME\nopen testdata/b.json\n",
		"# test log\ngetenv HOME\nchdir /tmp/x\nopen a.json\n",
		"# test log\nopen a.json\n",
	} {
		log := in.file + "." + strconv.Itoa(i)
		os.WriteFile(log, []byte(text), 0o644)
		in.add(log)
		if _, err := os.Stat(log); err == nil {
			t.Fatalf("the copy's log %s was left behind", log)
		}
	}
	in.save()
	want := "# test log\ngetenv HOME\nopen testdata/a.json\nopen testdata/b.json\n" +
		"getenv HOME\nchdir /tmp/x\nopen a.json\nchdir /pkg\nopen a.json\n"
	if got, _ := os.ReadFile(in.file); string(got) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestTheTimesOfARunAreKeptForTheNext(t *testing.T) {
	file := filepath.Join(t.TempDir(), "cache", "times.json")
	saveTimes(file, map[string]float64{"TestA": 1.5, "TestB": 0.25})
	saveTimes(file, map[string]float64{"TestB": 0.5})
	want := map[string]float64{"TestA": 1.5, "TestB": 0.5}
	if got := loadTimes(file); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := loadTimes(filepath.Join(t.TempDir(), "none.json")); len(got) != 0 {
		t.Fatalf("no file gave %v", got)
	}
}

// What a copy prints with -test.v=test2json, with the framing mark as \x16.
const copySaid = "\x16=== RUN   TestPasses\n" +
	"said past testing\n" +
	"    a_test.go:3: logged\n" +
	"\x16--- PASS: TestPasses (0.25s)\n" +
	"\x16=== NAME  \n" +
	"\x16=== RUN   TestFails\n" +
	"\x16=== RUN   TestFails/part\n" +
	"\x0f    a_test.go:9: wrong\x0e\n" +
	"\x16--- FAIL: TestFails/part (0.01s)\n" +
	"\x16=== NAME  TestFails\n" +
	"--- PASS: not a line of testing's\n" +
	"\x16--- FAIL: TestFails (1.50s)\n" +
	"\x16=== RUN   TestSkipped\n" +
	"    a_test.go:20: no git\n" +
	"\x16--- SKIP: TestSkipped (0.00s)\n" +
	"\x16FAIL\n"

func TestACopysOutputGivesEachTestsTime(t *testing.T) {
	got := map[string]string{}
	for _, p := range parse([]byte(copySaid)) {
		if p.test != "" {
			got[p.test] = p.verdict + " " + strconv.FormatFloat(p.secs, 'f', 2, 64)
		}
	}
	want := map[string]string{"TestPasses": "PASS 0.25", "TestFails": "FAIL 1.50", "TestSkipped": "SKIP 0.00"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// Without -v the run shows a failed test whole, and of the others only
// what they wrote themselves.
func TestWithoutVOnlyAFailedTestIsShownWhole(t *testing.T) {
	want := "said past testing\n" +
		"--- FAIL: TestFails (1.50s)\n" +
		"    a_test.go:9: wrong\n" +
		"--- FAIL: TestFails/part (0.01s)\n" +
		"--- PASS: not a line of testing's\n"
	if got := string(withoutVerdict(quiet(parse([]byte(copySaid))))); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// With -v alone the copy's lines carry no mark; the times are read all the
// same.
func TestTheTimesAreReadFromPlainVToo(t *testing.T) {
	parts := parse([]byte("=== RUN   TestA\n    a_test.go:3: logged\n--- PASS: TestA (0.75s)\nPASS\n"))
	if len(parts) != 2 || parts[0].test != "TestA" || parts[0].verdict != "PASS" || parts[0].secs != 0.75 {
		t.Fatalf("parts: %+v", parts)
	}
}

// A test that did not end is shown as the copy printed it.
func TestATestCutShortIsShownWhole(t *testing.T) {
	in := "\x16=== RUN   TestHangs\n    a_test.go:5: started\npanic: test timed out after 1s\n"
	want := "=== RUN   TestHangs\n    a_test.go:5: started\npanic: test timed out after 1s\n"
	parts := parse([]byte(in))
	if got := string(quiet(parts)); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if len(parts) != 1 || parts[0].verdict != "" {
		t.Fatalf("parts: %+v", parts)
	}
}
