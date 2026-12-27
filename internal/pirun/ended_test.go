package pirun

import (
	"context"
	"errors"
	"testing"
)

type fakeStdin func() error

func (f fakeStdin) Write(b []byte) (int, error) { return len(b), f() }
func (fakeStdin) Close() error                  { return nil }

// Every way a call fails because Pi has ended matches ErrEnded, and reads as
// it did.
func TestACallToAnEndedPiMatchesErrEnded(t *testing.T) {
	for _, c := range []struct {
		name, says string
		ended      bool
		write      func(p *Proc) error
	}{
		{"ended already", "Pi has ended", true, func(*Proc) error { return nil }},
		{"ends before it answers", "Pi ended before it answered", false, func(p *Proc) error {
			p.mu.Lock()
			defer p.mu.Unlock()
			for id, c := range p.waiting {
				close(c)
				delete(p.waiting, id)
			}
			return nil
		}},
		{"ends as it is written to", "write |1: broken pipe", false, func(*Proc) error { return errors.New("write |1: broken pipe") }},
	} {
		p := &Proc{waiting: map[string]chan Response{}, done: make(chan struct{})}
		p.stdin = fakeStdin(func() error { return c.write(p) })
		if c.ended {
			close(p.done)
		}
		_, err := p.Call(context.Background(), map[string]any{"type": "prompt"})
		if !errors.Is(err, ErrEnded) || err.Error() != c.says {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}
