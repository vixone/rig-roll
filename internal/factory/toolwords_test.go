package factory

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Every text of every tool, with all of them registered.
const allToolTexts = `process.env.RIGROLL_CAN_REBUILD = "1"; mod.default(pi);
const walk = (v) => { if (typeof v === "string") console.log(v);
  else if (v && typeof v === "object") Object.values(v).forEach(walk); };
`

// A phrase of the ALONE table that no description holds any more changes
// nothing: the agent alone would read the words about others.
func TestEveryAlonePhraseIsInATool(t *testing.T) {
	t.Setenv("RIGROLL_SKIP", "")
	t.Setenv("RIGROLL_GOALS", "1")
	t.Setenv("RIGROLL_JUNK", "1")
	got := extRunAs(t, true, strings.Join(extraOrder, ","), allToolTexts+`const all = Object.values(tools).flatMap((t) => { const out = [];
  const each = (v) => { if (typeof v === "string") out.push(v); else if (v && typeof v === "object") Object.values(v).forEach(each); };
  each(t); return out; });
console.log("MISSING:" + mod.ALONE.map(([a]) => a).filter((a) => !all.some((s) => s.includes(a))).join("|"));`)
	if _, missing, _ := strings.Cut(got, "MISSING:"); missing != "" {
		t.Fatalf("in no tool's text: %s", missing)
	}
}

// An agent alone in a team linked to another keeps message_member.
func TestALinkedTeamOfOneMessagesNoMember(t *testing.T) {
	drops := slices.DeleteFunc(slices.Clone(aloneDrops), func(n string) bool { return n == "message_member" })
	t.Setenv("RIGROLL_SKIP", strings.Join(drops, ","))
	got := extRunAs(t, true, "", allToolTexts+`walk(tools.message_member);`)
	if !strings.Contains(got, "A linked team's name") || regexp.MustCompile(`[Mm]embers?\b`).MatchString(strings.ReplaceAll(got, "message_member", "")) {
		t.Fatalf("message_member says:\n%s", got)
	}
}

// team_task keeps what no other tool does. It lists no values Pi checks, so
// that a team whose prompt says team_task create (edit, move, stop) still
// gets through to the hub, which does it (web's toolnames_test.go).
func TestTeamTaskOffersOnlyWhatNoOtherToolDoes(t *testing.T) {
	got := extRun(t, "", `const t = tools.team_task, p = t.parameters.properties;
console.log([p.action.enum, t.parameters.additionalProperties, p.action.description, Object.keys(p).join(",")].join("|"));
console.log(t.description);
console.log(tools.card_answer.description);`)
	lines := strings.Split(got, "\n")
	if lines[0] != "||close, reopen, continue, recheck, hand, take_back|action,id,title,text,noMerge,team,ids,reason" {
		t.Fatalf("team_task: %s", lines[0])
	}
	for _, want := range []string{"task_create", "task_edit", "task_move", "task_stop", "team_card"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in:\n%s", want, got)
		}
	}
}

// Any task in the Backlog takes new words, also one parked there part way
// (canEdit): the text must not say only one not started does.
func TestTaskEditSaysAParkedTaskCanBeEdited(t *testing.T) {
	got := extRun(t, "", `console.log(tools.task_edit.description);`)
	for _, want := range []string{"any in the Backlog (one parked part way too)", "A started task outside the Backlog keeps its text"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
}
