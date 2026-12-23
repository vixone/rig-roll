package factory

import (
	"fmt"
	"log"
	"strings"
	"sync"

	"rigroll/internal/worktree"
)

// What the fence (guard.go) cannot stop is seen: the checkout is read
// before and after a member's stage, and when it changed and a command of a
// member on the task may have changed it, the task and its merge card say
// so. rig-roll undoes nothing: the owner may have made the change.

type checkoutWatch struct {
	once    sync.Once
	root    string            // the checkout's top folder, git projects only
	touched map[string]string // task -> who ran a command that may have changed it; f.mu
}

// noteCommand marks the task of a member whose shell command may change the
// checkout. A refused command does not run, so it marks nothing.
func (f *Factory) noteCommand(m *Member, tool string, args map[string]any) {
	command, _ := args["command"].(string)
	if !f.git || command == "" || tool != "bash" && tool != "powershell" {
		return
	}
	f.mu.Lock()
	fc := f.fenceFor(m)
	f.mu.Unlock()
	if _, touched := fc.shell(command); !touched {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	m.mu.Lock()
	task := m.current
	m.mu.Unlock()
	if f.checkout.touched == nil {
		f.checkout.touched = map[string]string{}
	}
	f.checkout.touched[task] = f.memberName(m.Name)
}

// lookAtCheckout reads the checkout before a stage of task is sent. Call
// without f.mu.
func (f *Factory) lookAtCheckout(task string) *worktree.Checkout {
	if !f.git {
		return nil
	}
	f.mu.Lock()
	delete(f.checkout.touched, task)
	f.mu.Unlock()
	c, err := worktree.Look(f.Project, f.dir)
	if err != nil {
		log.Printf("rig-roll: the checkout could not be read before the stage of %s: %v", task, err)
		return nil
	}
	return &c
}

// sawCheckout says on the task what changed in the checkout while its stage
// ran, however the stage ended. Call without f.mu.
//
// shortcut: a stage cut off by a restart of rig-roll is not compared; keep
// the first reading in Run if that is ever missed.
func (f *Factory) sawCheckout(task, stage string, before *worktree.Checkout) {
	if before == nil {
		return
	}
	f.mu.Lock()
	who := f.checkout.touched[task]
	delete(f.checkout.touched, task)
	f.mu.Unlock()
	if who == "" {
		return
	}
	after, err := worktree.Look(f.Project, f.dir)
	if err != nil {
		log.Printf("rig-roll: the checkout could not be read after the stage of %s: %v", task, err)
		return
	}
	changes := before.Changes(f.Project, after)
	if len(changes) == 0 {
		return
	}
	said := fmt.Sprintf("Your checkout changed while the %s stage of %s ran, and a command of %s had touched it: %s. rig-roll undid nothing: look at your checkout.", stage, task, who, strings.Join(changes, "; "))
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.items[task]
	if it == nil || it.Run == nil || f.isClosed() {
		return
	}
	it.Run.Checkout = append(it.Run.Checkout, said)
	it.Blocks = append(it.Blocks, Block{Who: "rig-roll", To: "you", Text: said, At: now()})
	f.saveItem(it)
}

// checkoutEvidence is the merge card's warnings about the checkout.
func checkoutEvidence(r *Run) []string {
	var ev []string
	for _, s := range r.Checkout {
		ev = append(ev, "Warning: "+s)
	}
	return ev
}
