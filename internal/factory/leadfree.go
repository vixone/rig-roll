package factory

import (
	"cmp"
	"fmt"
	"strings"

	"rigroll/internal/ofs"
)

// Steps rig-roll takes itself when there is nothing for the Lead to judge
// (T-70), so a task costs the Lead fewer turns. A team that wants the Lead
// on every route and report sets x-rig-roll.leadRoutes: ask in its
// factory.yaml (ofs.Factory.AskLead).

// verdictRoute is the next stage after the review stage when the
// Reviewer's verdict leaves only one way: "ready" and exactly one way to
// the end, or "changes needed" and exactly one way back to the implement
// stage. It returns the stage and the verdict, or "" when the Lead must
// choose: no clear verdict, no such way, or more than one. Call with f.mu
// held.
func (f *Factory) verdictRoute(it *Item, from string, edges []ofs.Edge) (string, string) {
	if f.def.AskLead {
		return "", ""
	}
	rs, impl := f.reviewStage(), f.implementStage()
	if rs == nil || impl == nil {
		return "", ""
	}
	return pickByVerdict(it.Run.Handover, from, rs.Name, impl.Name, edges)
}

// pickByVerdict is verdictRoute's choice: review and build name the
// review and implement stages.
func pickByVerdict(handover, from, review, build string, edges []ofs.Edge) (string, string) {
	if from != review {
		return "", ""
	}
	said := verdict(handover)
	want := ""
	switch said {
	case "ready":
		want = "end"
	case "changes needed":
		want = build
	default:
		return "", ""
	}
	n := 0
	for _, e := range edges {
		if e.Stage == want {
			n++
		}
	}
	if n != 1 {
		return "", ""
	}
	return want, said
}

// ownReport is the report rig-roll writes itself, and the task's summary,
// when a run ended with nothing for the Lead to judge: the Reviewer said
// ready, or a small task was built. Empty when the Lead writes it: the
// owner said no at a gate, a stage ran too often, the verdict is missing
// or not ready, or the team asks the Lead. Call with f.mu held.
func (f *Factory) ownReport(it *Item) (string, string) {
	r := it.Run
	if f.def.AskLead || r.Declined || strings.TrimSpace(r.Handover) == "" {
		return "", ""
	}
	var b strings.Builder
	var sum string
	who := f.memberName(r.From)
	said, need, rest := splitShort(r.Handover) // phoneshort.go
	switch {
	case r.Route != "small" && f.reviewStage() != nil && r.Stage == f.reviewStage().Name && verdict(r.Handover) == "ready":
		said = cmp.Or(said, fmt.Sprintf("It is built, and %s found it ready.", who))
		fmt.Fprintf(&b, "Done: %s's verdict is ready.", who)
		sum = "Reviewed: ready."
	case r.Route == "small" && f.implementStage() != nil && r.Stage == f.implementStage().Name:
		said = cmp.Or(said, fmt.Sprintf("%s built it, with no review.", who))
		fmt.Fprintf(&b, "Done: a small task, built by %s with no plan and no review.", who)
		sum = "Built: a small task."
	default:
		return "", ""
	}
	if first := firstLine(rest); first != "" {
		if strings.Count(first, "**")%2 == 1 {
			first = strings.Replace(first, "**", "", 1) // firstLine took the other
		}
		fmt.Fprintf(&b, " %s's hand-over starts: %s", who, first)
	}
	short := "In short: " + said + "\n" // the same paragraph as "Done:"
	if need != "" {
		short += "You need to: " + need + "\n"
	}
	b.WriteString("\n\nWhat was done, how it was checked and what is left are in the hand-overs above.")
	if shots := f.shotsLine(it); shots != "" {
		b.WriteString("\n\n" + strings.TrimSpace(shots))
	}
	if f.git {
		b.WriteString(" rig-roll's check runs before the merge card.")
		sum += " The merge card is next."
	}
	if f.st.Config.Auto {
		b.WriteString("\n\nAuto mode was on: no one asked you at the gates; the hand-overs state the team's assumptions.")
	}
	return short + b.String(), sum
}
