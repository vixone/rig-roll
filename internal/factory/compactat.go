package factory

import (
	"errors"
	"strconv"
	"strings"
)

// What comes when a member's chat is full: a fresh start, or Pi's own
// compaction, at the member's number (MemberState.HandoverAt). For a
// compaction rigroll-tools.ts moves the point of the member's own Pi, so it
// holds for every model the member runs on and no shared setting is written.

// The two choices, as the page and team_seat name them. A member's saved
// state holds whenCompact or nothing.
const (
	whenFresh   = "fresh"
	whenCompact = "compact"
)

// compactLowest is the smallest number taken for a compaction: much below
// it, Pi could compact after nearly every call.
const compactLowest = 50000

// compactFaultWords start the extension's notice (rigroll-tools.ts) that its
// Pi does not take the number.
const compactFaultWords = "rig-roll could not set where compaction comes"

func (ms *MemberState) whenFull() string {
	if ms != nil && ms.WhenFull == whenCompact {
		return whenCompact
	}
	return whenFresh
}

// limit is the member's number, whatever comes at it; 0 is never.
func (ms *MemberState) limit() int {
	if ms == nil || ms.HandoverAt == nil {
		return defaultHandoverAt
	}
	return *ms.HandoverAt
}

// compactAt is the context size at which the member's chat is compacted; 0
// for a member that starts fresh instead.
func (ms *MemberState) compactAt() int {
	if ms.whenFull() != whenCompact {
		return 0
	}
	return ms.limit()
}

// checkFull refuses a change of what comes, or of its number.
func (ms *MemberState) checkFull(p MemberPatch) error {
	when, at := ms.whenFull(), ms.limit()
	if p.WhenFull != nil {
		when = *p.WhenFull
	}
	if p.HandoverAt != nil {
		at = *p.HandoverAt
	}
	if when != whenFresh && when != whenCompact {
		return errors.New("When the chat is full is fresh (a fresh start) or compact (compaction).")
	}
	if when == whenCompact && at > 0 && at < compactLowest {
		return errors.New("Compaction comes at 50,000 tokens or more, or 0 for never.")
	}
	return nil
}

// setFull stores the change and reports whether the member's Pi has to
// restart to take it.
func (ms *MemberState) setFull(p MemberPatch) bool {
	was := ms.compactAt()
	if p.WhenFull != nil {
		ms.WhenFull = ""
		if *p.WhenFull == whenCompact {
			ms.WhenFull = whenCompact
		}
	}
	if p.HandoverAt != nil {
		ms.HandoverAt = new(*p.HandoverAt)
	}
	return ms.compactAt() != was
}

// compactEnv is always set, so that a Pi never takes the number of whoever
// started rig-roll.
func (m *Member) compactEnv() string {
	return "RIGROLL_COMPACT_AT=" + strconv.Itoa(m.state().compactAt())
}

// compactFault shows the extension's notice as an error.
func (m *Member) compactFault(notice string) {
	if strings.HasPrefix(notice, compactFaultWords) {
		m.f.emit(Event{Kind: "error", Member: m.Name, Copy: m.Copy, Text: notice})
	}
}

// WhenFull is what comes when the chat of a role is full: fresh or compact.
func (f *Factory) WhenFull(role string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.st.Members[role].whenFull()
}
