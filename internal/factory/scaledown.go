package factory

import "fmt"

// Scaling down (T-315): a seat that runs more copies than it may now
// drains. Its idle copies stop at once; a working one finishes its stage,
// gets no new one and stops.

// mayRun is how many copies a seat may run now: its fixed number, else its
// lowest with Scaling off (at least one), else its highest. The loop, the
// choice of a copy and the start of new tasks all go by it.
func mayRun(fixed *int, off bool, lowest, highest int) int {
	switch {
	case fixed != nil:
		return *fixed
	case off:
		return max(lowest, 1)
	}
	return highest
}

// reachOf is a seat's count for the split rules: a number fixed below the
// highest must not take them out of the Lead's prompt, which would start
// its Pi again. Call with f.mu held.
func (f *Factory) reachOf(r *Role) int {
	if f.st.Config.NoScale {
		return f.mostOf(r)
	}
	return max(f.mostOf(r), r.Highest)
}

// copiesAtWork counts a role's copies that are at work, but not but. Call
// with f.mu held.
func (f *Factory) copiesAtWork(r *Role, but *Member) int {
	n := 0
	for _, c := range r.copies {
		if c != but && (f.ending[c.Copy] != "" || f.copyBusy(c)) {
			n++
		}
	}
	return n
}

// seatFull says whether m gets nothing new: its seat runs more copies than
// it may, and as many others as it may run are at work. Call with f.mu held.
func (f *Factory) seatFull(r *Role, m *Member) bool {
	most := f.mostOf(r)
	return len(r.copies) > most && f.copiesAtWork(r, m) >= most
}

// drainWaitText says what a task waits for while its seat drains, or "".
// Call with f.mu held.
func (f *Factory) drainWaitText(r *Role) string {
	most := f.mostOf(r)
	if len(r.copies) <= most {
		return ""
	}
	n := f.copiesAtWork(r, nil)
	until := fmt.Sprintf("fewer than %d are", most)
	if most == 1 {
		until = "none is"
	}
	switch {
	case most == 0:
		return fmt.Sprintf("Waiting for %s: %s.", f.memberName(r.Name), f.mostWhy(r))
	case n < most:
		return ""
	}
	return fmt.Sprintf("Waiting for %s: %d %s at work and %s now. It goes on when %s.", f.memberName(r.Name), n, plural2(n, "copy is", "copies are"), f.mostWhy(r), until)
}

// pastWords ends a Scaling line when a seat runs past more copies than it
// may; what names what they are past.
func pastWords(past int, what string) string {
	switch {
	case past <= 0:
		return ""
	case past == 1:
		return fmt.Sprintf(" 1 copy is past %s and stops as it finishes.", what)
	}
	return fmt.Sprintf(" %d copies are past %s and stop as they finish.", past, what)
}
