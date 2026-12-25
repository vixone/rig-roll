package web

import (
	"strings"
	"testing"
)

// Rename shows on any task that is not finished; its form holds only the
// title, and saving it sends only the title.
func TestRenameShowsOnAStartedTask(t *testing.T) {
	src := pageScript(t)
	js := fn(t, src, "canRenameTask") + tagJS + `
function saveEdit() {}
const S = { edit: { id: 'T-1', title: 'Tasks: <b>x</b>', text: 'Make it', titleOnly: true } };
` + fn(t, src, "editForm") + `
const c = (it) => canRenameTask(Object.assign({ id: 'T-1', kind: 'conversation', state: 'open', run: { step: 'work' } }, it));
console.log([c({}), c({ active: 'running' }), c({ run: { step: 'start' } }), c({ state: 'done' }), c({ run: { step: 'done' } }), c({ run: { step: 'work', paused: 'closed' } }), c({ kind: 'work' })].join(' '));
console.log(editForm());
`
	out := node(t, js)
	if !strings.HasPrefix(out, "true true true false false false false\n") {
		t.Fatalf("canRenameTask: %s", out)
	}
	if !strings.Contains(out, `value="Tasks: <b>x</b>"`) || strings.Contains(out, "edit-text") || !strings.Contains(out, "only its title changes") {
		t.Fatalf("form: %s", out)
	}
	for _, s := range []string{"canRenameTask(it)) menu.push({ label: 'Rename',", "e.titleOnly ? { title: e.title }"} {
		if !strings.Contains(src, s) {
			t.Errorf("the page has no %s", s)
		}
	}
}
