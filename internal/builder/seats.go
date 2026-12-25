package builder

// The project's facts in every member's prompt, and what the card shows of
// each member before Launch.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"rigroll/internal/factory"
	"rigroll/internal/ofs"
)

// Step is one stage a member works, as the card shows it.
type Step struct {
	Name   string `json:"name"`
	Prompt string `json:"prompt"`
	Ask    string `json:"ask,omitempty"`
	Back   string `json:"back,omitempty"` // the earlier stage it can send back to
}

// addFacts appends facts to every worker's prompt in the spec folder dir, as
// its Project facts.
func addFacts(dir, facts string) error {
	if facts = strings.TrimSpace(facts); facts == "" {
		return nil
	}
	files, err := filepath.Glob(filepath.Join(dir, "workers", "*", "worker.md"))
	if err != nil {
		return err
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		body := strings.TrimRight(string(data), "\n") + "\n\n" + factory.FormatSections(map[string]string{"facts": facts})
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// fillSeat gives a member of the card its whole prompt, tools, extras and
// stages, as the checked definition holds them.
func fillSeat(m *MemberSpec, def *ofs.Factory) {
	w := def.Workers[m.Name]
	m.Prompt = w.Prompt
	m.Tools, m.Extras = factory.Seat(w)
	m.Steps = nil
	var earlier []string
	for _, s := range def.Blueprint.Root.Stages {
		if s.Worker == m.Name {
			step := Step{Name: s.Name, Prompt: s.Prompt}
			if len(s.Gates) > 0 {
				step.Ask = s.Gates[0].Prompt
			}
			for _, e := range s.To {
				if slices.Contains(earlier, e.Stage) {
					step.Back = e.Stage
				}
			}
			m.Steps = append(m.Steps, step)
		}
		earlier = append(earlier, s.Name)
	}
}
