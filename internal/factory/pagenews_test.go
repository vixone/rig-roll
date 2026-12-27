package factory

import "testing"

// The page's news (T-400): the list says when a task ended and whether it
// failed, and one task tells the same words of its end as the phone.
func TestAnEndedTaskTellsThePageWhenAndHow(t *testing.T) {
	f, _ := held(t, linear, "analyst:spec", "builder:implement")
	end := func(title, lane, summary, report string, failed bool) string {
		id := newTask(f, title)
		f.mu.Lock()
		defer f.mu.Unlock()
		it := f.items[id]
		f.park(it, lane, "")
		it.Summary, it.Report, it.Failed = summary, report, failed
		f.saveItem(it)
		return id
	}
	done := end("new", LaneDone, "Merged.", "In short: It is **fast** now.\nYou need to: restart.\n\nDone: cached.", false)
	old := end("old", LaneDone, "Merged.", "## Report\n\nThe list loads at once. It was slow.", false)
	failed := end("bad", LaneStopped, "Stopped: the model is down", "", true)
	stopped := end("halt", LaneStopped, "Stopped at build. Press Continue to go on.", "", false)
	open := newTask(f, "open")

	list := map[string]*ItemSummary{}
	for _, s := range f.Items() {
		list[s.ID] = s
	}
	for _, c := range []struct {
		id     string
		ended  bool
		failed bool
	}{{done, true, false}, {old, true, false}, {failed, true, true}, {stopped, true, false}, {open, false, false}} {
		if s := list[c.id]; (s.EndedAt != "") != c.ended || s.Failed != c.failed {
			t.Errorf("%s: ended %q, failed %v", s.Title, s.EndedAt, s.Failed)
		}
	}
	for _, c := range []struct{ id, sentence, report, need string }{
		{done, "It is **fast** now.", "Done: cached.", "restart."},
		{old, "", "## Report\n\nThe list loads at once. It was slow.", ""},
		{failed, "The model is down.", "", "look at the task in rig-roll."},
		{stopped, "Stopped at build.", "", "press Continue to go on."},
	} {
		n, ok := f.EndOf(c.id)
		if !ok || n.Sentence != c.sentence || n.Report != c.report || n.Need != c.need {
			t.Errorf("%s: %v %q, %q, %q", c.id, ok, n.Sentence, n.Report, n.Need)
		}
	}
	if _, ok := f.EndOf(open); ok {
		t.Error("an open task has an end")
	}
}
