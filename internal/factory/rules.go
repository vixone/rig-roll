package factory

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"rigroll/internal/ofs"
	"rigroll/internal/store"
)

// A member's rules are the Rules section of its worker.md: the owner writes
// them on the member's Prompt page, and a Yes on a retro's card adds one.
// They are in every prompt in full, as the whole file is.

// RulesHeading is the heading of the Rules section.
const RulesHeading = ofs.RulesHeading

func (f *Factory) workerPath(member string) string {
	return filepath.Join(DefDir(f.Project), "workers", member, "worker.md")
}

// addRule puts one rule at the end of a member's Rules section. A rule that
// is there already is not added again.
func (f *Factory) addRule(member, text string) error {
	if strings.TrimSpace(text) == "" {
		return errors.New("The rule is empty.")
	}
	f.yamlMu.Lock()
	defer f.yamlMu.Unlock()
	if err := addRules(f.workerPath(member), []string{text}); err != nil {
		return err
	}
	if err := f.reload(false); err != nil {
		return err
	}
	f.emit(Event{Kind: "note", Member: member, Text: "A rule from you: " + ClipRunes(strings.TrimSpace(text), 300)})
	return nil
}

// ruleLine is a rule as one item of the section's list. Its further lines
// are indented, so none of them reads as a heading.
func ruleLine(text string) string {
	text = strings.TrimPrefix(strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n")), "- ")
	return "- " + strings.ReplaceAll(text, "\n", "\n  ")
}

// addRules writes into a worker.md the rules its Rules section does not
// hold yet.
func addRules(path string, texts []string) error {
	_, body, _, err := readPrompt(path)
	if err != nil {
		return err
	}
	sec := ParseSections(body)
	was := sec["rules"]
	for _, t := range texts {
		if line := ruleLine(t); !strings.Contains("\n"+sec["rules"]+"\n", "\n"+line+"\n") {
			sec["rules"] = strings.TrimSpace(sec["rules"] + "\n" + line)
		}
	}
	if sec["rules"] == was {
		return nil
	}
	return writePrompt(path, FormatSections(sec))
}

// moveRules moves a member's rules out of its notes, where they were kept
// until 2026-12-23, into its Rules section. The prompt is written first, so
// a run cut short in between is done again without a rule twice or lost.
func (f *Factory) moveRules(member string) (moved bool, err error) {
	var ns []struct {
		Note
		Rule bool `json:"rule"`
	}
	f.notesMu.Lock()
	defer f.notesMu.Unlock()
	if _, err := store.ReadJSON(f.notesPath(member), &ns); err != nil {
		return false, nil // left as it is: ReadNotes tells of it
	}
	var rules []string
	kept := []Note{}
	for _, n := range ns {
		if n.Rule {
			rules = append(rules, n.Text)
		} else {
			kept = append(kept, n.Note)
		}
	}
	if len(rules) == 0 {
		return false, nil
	}
	if err := addRules(f.workerPath(member), rules); err != nil {
		return false, fmt.Errorf("The rules of %s could not be moved into its prompt: %w", member, err)
	}
	return true, store.WriteJSON(f.notesPath(member), kept)
}
