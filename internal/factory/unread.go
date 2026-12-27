package factory

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"rigroll/internal/pirun"
)

// Pi takes a steer while it settles a turn, when no run is left to read it: it
// stays in Pi's queue until the next prompt. So a turn that was steered ends
// only once that queue is looked at, and words left in it go to Pi again, as a
// prompt, in the same turn.

// steeredWords is one steer Pi was given in the turn under way.
type steeredWords struct {
	stops  int     // m.stops when it was sent
	images []image // clear_queue gives back text only
}

// errTurnOver is send's answer to a steer no run of this turn would read.
var errTurnOver = errors.New("Agent is not running")

// noteSteer keeps a steer on its way to Pi. Call with m.mu held.
func (m *Member) noteSteer(cmd map[string]any) (*steeredWords, error) {
	if !m.busy || m.ending {
		return nil, errTurnOver
	}
	images, _ := cmd["images"].([]image)
	w := &steeredWords{m.stops, images}
	m.steered = append(m.steered, w)
	return w, nil
}

// forgetSteer drops the note of a steer Pi did not take.
func (m *Member) forgetSteer(w *steeredWords) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.steered = slices.DeleteFunc(m.steered, func(x *steeredWords) bool { return x == w })
}

// noSteers is how a turn begins, and how it ends with ending. Call with m.mu
// held.
func (m *Member) noSteers(ending bool) {
	m.steered, m.ending, m.resumed = nil, ending, false
}

// wordsLeft is asked as a turn settles. It reports that words may be left
// unread: the turn then goes on until readLeft has looked.
func (m *Member) wordsLeft(settled pirun.Event, aborted bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !aborted && len(m.steered) > 0 && m.proc != nil {
		go m.readLeft(m.proc, settled) // not on Pi's reader, which brings the answers
		return true
	}
	m.noSteers(true)
	return false
}

// lookInRun says whether a message is the Lead's look steer read in the run it
// was sent to. Read late, its reply must not take the place of the hand-over.
func (m *Member) lookInRun(content []byte) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.resumed && isLookSteer(content)
}

// readLeft gives Pi the words it left unread, or else ends the turn.
func (m *Member) readLeft(p *pirun.Proc, settled pirun.Event) {
	sent, err := m.promptLeft(p)
	if sent {
		return
	}
	select {
	case <-p.Done(): // exited ends the turn
		return
	default:
	}
	if err != nil {
		// A member's messages are saved, and go again unless its session
		// has them (mail.go). The Lead's are steers of rig-roll's own.
		again := "Messages its session does not have are sent again. "
		if m.Name == m.f.def.Foreman {
			again = "Write it again. "
		}
		m.f.emit(Event{Kind: "error", Member: m.Name, Copy: m.Copy, Text: m.f.Named("What was written to this member as its turn ended may not have been read. ") + again + m.signInRefusal(err).Error()})
	}
	m.onEvent(settled)
}

// promptLeft takes Pi's queue and prompts it with what is still to be read.
// It reports whether a run now reads that.
func (m *Member) promptLeft(p *pirun.Proc) (bool, error) {
	toPiStep(m, "left", "")
	// A steer on its way is waited for, and a Stop waits for the prompt.
	m.sendMu.Lock()
	defer m.sendMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var queued struct{ Steering, FollowUp []string }
	resp, err := p.Call(ctx, map[string]any{"type": "clear_queue"})
	if err == nil {
		err = json.Unmarshal(resp.Data, &queued)
	}
	if err != nil {
		m.mu.Lock()
		m.steered = nil
		m.mu.Unlock()
		return false, err
	}
	m.mu.Lock()
	words, images := stillSaid(queued.Steering, m.steered, m.stops)
	words = append(words, queued.FollowUp...)
	m.steered = nil
	m.resumed = len(words) > 0
	// The turn stays failed, whatever becomes of the words.
	m.leftErr = cmp.Or(m.leftErr, m.runErr)
	m.mu.Unlock()
	if len(words) == 0 {
		return false, nil
	}
	cmd := map[string]any{"type": "prompt", "message": strings.Join(words, "\n\n")}
	if len(images) > 0 {
		cmd["images"] = images
	}
	resp, err = p.Call(ctx, cmd)
	if err != nil && strings.Contains(err.Error(), "already") {
		// An extension started a run as the turn settled.
		cmd["type"] = "steer"
		resp, err = p.Call(ctx, cmd)
	}
	var d struct{ Disposition string }
	json.Unmarshal(resp.Data, &d)
	return err == nil && d.Disposition != "handled", err
}

// stillSaid picks, of the texts Pi gave back, those to send again. Pi reads its
// queue in order, so they are the last steers it was given, whatever it made of
// their text. rig-roll's own notes were for the turn that ended, and what a
// Stop dropped stays dropped.
func stillSaid(queued []string, given []*steeredWords, stops int) (words []string, images []image) {
	left := slices.DeleteFunc(slices.Clone(queued), func(t string) bool {
		return strings.HasPrefix(t, midStageMark) || strings.HasPrefix(t, checkNoteMark) || strings.HasPrefix(t, criteriaNoteMark)
	})
	for i, t := range left {
		if j := len(given) - len(left) + i; j >= 0 {
			if given[j].stops != stops {
				continue
			}
			images = append(images, given[j].images...)
		}
		words = append(words, t)
	}
	return words, images
}
