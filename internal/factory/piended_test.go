package factory

import (
	"errors"
	"fmt"
	"testing"

	"rigroll/internal/pirun"
)

// A Lead's turn is kept, to be sent again, for every error that says its Pi
// ended, and for no other. pirun's tests show which of its errors match
// pirun.ErrEnded.
func TestAnEndedPiSendsTheLeadsTurnAgain(t *testing.T) {
	f := heldOpen(t, oneBuilder(t))
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range []struct {
		err  error
		kept bool
	}{
		{errEnded, true},
		{pirun.ErrEnded, true},
		{fmt.Errorf("no answer: %w", pirun.ErrEnded), true},
		{errors.New("Pi refused prompt: busy"), false},
		{errors.New("Pi has ended"), false}, // the words alone say nothing
	} {
		turn := &leadTurn{ID: "L-1", Running: true}
		f.st.LeadQueue = []*leadTurn{turn}
		if kept := f.keepEnded("L-1", &leadResult{err: c.err}, false); kept != c.kept || turn.Running == c.kept {
			t.Errorf("%v: kept %v, running %v", c.err, kept, turn.Running)
		}
	}
	f.st.LeadQueue = nil
}
