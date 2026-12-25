package builder

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// What rig-roll refuses, and how it says to mend it.
func TestAProposalThatBreaksTheGuideIsRefused(t *testing.T) {
	b, _ := newBuilder(t)
	const lead, researcher, builder, reviewer = 0, 1, 2, 3
	for _, c := range []struct {
		name   string
		break_ func(*Proposal)
		want   string
	}{
		{"empty role", func(p *Proposal) { p.Members[reviewer].Who = " " }, "who: "},
		{"empty never", func(p *Proposal) { p.Members[reviewer].Never = "" }, "never: the lines it must not cross"},
		{"empty report", func(p *Proposal) { p.Members[reviewer].Report = "" }, "report: what its last message holds"},
		{"empty done", func(p *Proposal) { p.Members[reviewer].Done = "" }, "done: what someone can check"},
		{"unknown tool", func(p *Proposal) { p.Members[builder].Tools = []string{"edit", "shell"} }, `has no tool "shell"`},
		{"unknown extra", func(p *Proposal) { p.Members[builder].Extras = []string{"search"} }, `has no extra "search"`},
		{"reviewer that writes", func(p *Proposal) { p.Members[reviewer].Tools = []string{"read", "edit"} }, "leave edit and write out"},
		{"lead with bash", func(p *Proposal) { p.Members[lead].Tools = []string{"read", "bash"} }, "leave edit, write and bash out"},
		{"builder that cannot write", func(p *Proposal) { p.Members[builder].Tools = []string{"read"} }, "give it edit and write"},
		{"no stage", func(p *Proposal) { p.Members = append(p.Members, member("idler", "custom")) }, "works in no stage"},
		{"back to no stage", func(p *Proposal) { p.Stages[2].Back = "test" }, "name an earlier stage"},
		{"back to itself", func(p *Proposal) { p.Stages[2].Back = "review" }, "name an earlier stage"},
		{"back from a builder", func(p *Proposal) { p.Stages[1].Back = "plan" }, "only a review or verify stage"},
		{"no facts", func(p *Proposal) { p.Facts = "" }, "give facts"},
		{"reviewer without a shell", func(p *Proposal) { p.Members[reviewer].Extras = []string{"git"} }, "add shell"},
		{"browser elsewhere", func(p *Proposal) { p.Members[builder].Extras = []string{"browser"} }, "only drives rig-roll"},
		{"shouting", func(p *Proposal) { p.Members[builder].Does = "You MUST test." }, `"MUST"`},
		{"shouting in a stage", func(p *Proposal) { p.Stages[0].Prompt = "IMPORTANT: plan." }, `"IMPORTANT"`},
		{"be careful", func(p *Proposal) { p.Members[builder].Never = "Be careful." }, `"Be careful"`},
		{"checks without Go", func(p *Proposal) {
			os.Remove(filepath.Join(p.Folder, "go.mod"))
			p.Members[builder].Extras = []string{"checks"}
		}, "only run Go"},
		{"report ends without a review", func(p *Proposal) { p.Result = true; p.Stages = p.Stages[:2] }, "last stage"},
		{"report team with a second check", func(p *Proposal) { p.Result = true; p.Stages[0].Worker = "reviewer" }, "only the last stage is a check"},
		{"report team that writes", func(p *Proposal) { p.Result = true }, "role custom or spec"},
		{"report team with a shell", func(p *Proposal) { p.Result = true; p.Members[reviewer].Extras = []string{"shell"} }, "leave shell out"},
		{"report team without Always", func(p *Proposal) { p.Result = true }, "- Always:"},
	} {
		p := codeTeam(t)
		c.break_(&p)
		chat, _ := b.Open("factory")
		_, err := b.ProposeFactory(chat.ID, p)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want %q in:\n%v", c.name, c.want, err)
		}
		if got, _ := b.Get(chat.ID); got.Proposal != nil {
			t.Errorf("%s: the refused proposal reached the card", c.name)
		}
	}
}
