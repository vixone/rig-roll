package fake

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A test that sees a steer in $FAKEPI_LOG ends the turn at once, so the fake
// must have taken or refused it by the time the line is there.
func TestALoggedSteerIsAlreadyTakenOrRefused(t *testing.T) {
	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := os.Stdout
	os.Stdout = null // the fake's answers
	t.Cleanup(func() {
		os.Stdout = out
		null.Close()
		streaming, steering, onLog = false, nil, func() {}
	})
	for _, c := range []struct {
		name, line       string
		running, refused bool
	}{
		{"a steer in a turn", `{"type":"steer","message":"m"}`, true, false},
		{"a follow-up in a turn", `{"type":"follow_up","message":"m"}`, true, false},
		{"a steer with no turn", `{"type":"steer","message":"m"}`, false, true},
		{"a prompt queued in a turn", `{"type":"prompt","message":"m","streamingBehavior":"steer"}`, true, false},
		{"a prompt refused in a turn", `{"type":"prompt","message":"m"}`, true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			log := filepath.Join(t.TempDir(), "log")
			t.Setenv("FAKEPI_LOG", log)
			streaming, steering = c.running, nil
			lines := 0
			// Looked at as the line is written, not some time after it.
			onLog = func() {
				lines++
				line, _ := os.ReadFile(log)
				no, _ := os.ReadFile(log + ".refused")
				taken := slices.Contains(steering, "m")
				if len(line) == 0 || taken == c.refused || (len(no) > 0) != c.refused {
					t.Errorf("logged %q with the words taken %v and refused %q", line, taken, no)
				}
			}
			command([]byte(c.line))
			if lines != 1 {
				t.Errorf("logged %d times", lines)
			}
		})
	}
}
