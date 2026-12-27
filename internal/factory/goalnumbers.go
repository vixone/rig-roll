package factory

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// The numbers of a goal's plan. Where the goal's words name a number of
// workers or a spending cap, the Lead gives it to goal_split with those words,
// and rig-roll takes it only when the goal has them and they name that number.
// So no goal runs without a cap unless its own words say so. In auto mode the
// plan then starts by itself (autoAnswer, startPlans).

// SaidNumber is a number the goal names, with the words that name it.
type SaidNumber struct {
	Number float64 `json:"number"`
	Words  string  `json:"words"`
}

// PlanSaid is what a goal_split says beside its pieces: the numbers it takes
// from the goal's words, and why a narrow split is filed (narrow.go).
type PlanSaid struct {
	Workers, Cap *SaidNumber
	Reason       string
}

const saidLimit = 80 // characters of the quoted words

// goalTexts is what the owner asked for in a goal: the task, what he wrote on
// it and his own words on an earlier plan. A handed goal's words are the
// giving team's.
func goalTexts(it *Item) []string {
	texts := []string{it.Run.Request}
	for _, b := range it.Blocks {
		if b.Who == "you" {
			texts = append(texts, b.Text)
		}
	}
	for _, d := range it.Decisions {
		if d.Kind == "plan" && d.Answer == "other" && !d.Auto {
			texts = append(texts, d.Text)
		}
	}
	return texts
}

// unreadWords are the owner's messages about a goal that the Lead has not had
// yet: they wait for its running turn to end, and in auto mode the plan would
// start before it read them. Call with f.mu held.
func (f *Factory) unreadWords(task string) []string {
	var words []string
	for _, t := range f.st.LeadQueue {
		if t.Task == task && t.Kind == "owner" && !t.Running {
			words = append(words, t.Prompt)
		}
	}
	return words
}

// planNumbers are the numbers the plan of a goal proposes, and the lines of
// its card that say where they come from. Call with f.mu held.
func (f *Factory) planNumbers(it *Item, said PlanSaid) (PlanNumbers, []string, error) {
	n := PlanNumbers{Workers: goalWorkers, Cap: goalCap}
	texts := goalTexts(it)
	// The most: what the seat that builds the pieces can run.
	most, seat := 1, "the builder"
	if st := f.implementStage(); st != nil {
		if r := f.role(st.Worker); r != nil {
			most, seat = min(r.Highest, goalMostWorkers), f.memberName(st.Worker)
		}
	}
	limit := seat + " can run here"
	if most == goalMostWorkers {
		limit = "a plan can have"
	}
	var lines []string
	if w := said.Workers; w != nil {
		if err := checkSaid(texts, false, *w); err != nil {
			return n, nil, err
		}
		line := fmt.Sprintf("Workers: the goal says %q.", flatWords(w.Words))
		n.Workers = int(min(w.Number, float64(most)))
		if w.Number > float64(most) {
			line = fmt.Sprintf("Workers: the goal says %q, lowered from %.0f to %d, the most %s.", flatWords(w.Words), w.Number, most, limit)
		}
		lines = append(lines, line)
	} else if n.Workers > most {
		n.Workers = most
		lines = append(lines, fmt.Sprintf("Workers: %d, not the usual %d: that is the most %s.", most, goalWorkers, limit))
	}
	if c := said.Cap; c != nil {
		if err := checkSaid(texts, true, *c); err != nil {
			return n, nil, err
		}
		n.Cap = c.Number
		lines = append(lines, fmt.Sprintf("Spending cap: the goal says %q.", flatWords(c.Words)))
	}
	return n, lines, nil
}

var (
	workerWordsRE = regexp.MustCompile(`(?i)\b(workers?|agents?|copy|copies|builders?|at once|in parallel)\b`)
	moneyWordsRE  = regexp.MustCompile(`(?i)\$|\b(dollars?|usd|caps?|capped|budgets?|spend|spending)\b`)
	noCapRE       = regexp.MustCompile(`(?i)\b(no (spend(ing)? |cost |dollar )?cap\b|no (spend(ing)? |budget )limit\b|without (a |any )?(spend(ing)? )?cap\b|remove the (spend(ing)? )?cap\b|uncapped\b|unlimited (budget|spend(ing)?)\b|cap (of |at |to )?\$?0($|[^\d.,]|[.,]($|\D)))`)
	saidNumberRE  = regexp.MustCompile(`\d+(,\d{3})*(\.\d+)?k?\b|[a-z]+`)
)

var numberNames = strings.Fields("one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty")

// checkSaid refuses a number the goal's words do not name.
func checkSaid(texts []string, isCap bool, s SaidNumber) error {
	field, without := "workers", fmt.Sprintf("%d workers", goalWorkers)
	if isCap {
		field, without = "cap", "a cap of "+Dollars(goalCap)
	}
	words := flatWords(s.Words)
	refuse := func(why string) error {
		return errors.New(why + " Copy the words exactly from the goal, or leave " + field + " out: the plan then proposes " + without + ".")
	}
	switch {
	case words == "":
		return refuse("Give the words of the goal that name the " + field + ".")
	case len([]rune(words)) > saidLimit:
		return refuse(fmt.Sprintf("Quote at most %d characters for %s.", saidLimit, field))
	case !slices.ContainsFunc(texts, func(t string) bool { return quotes(t, words) }):
		return refuse(fmt.Sprintf("The goal's text does not say %q.", words))
	case !isCap && (s.Number < 1 || s.Number != math.Trunc(s.Number) || !workerWordsRE.MatchString(words) || !holdsNumber(words, s.Number)):
		return refuse(fmt.Sprintf("%q does not name %v workers.", words, s.Number))
	case isCap && s.Number == 0 && !noCapRE.MatchString(words):
		return refuse(fmt.Sprintf("%q does not say there is no spending cap.", words))
	case isCap && s.Number != 0 && (!moneyWordsRE.MatchString(words) || !holdsNumber(words, s.Number)):
		return refuse(fmt.Sprintf("%q does not name a spending cap of %v dollars.", words, s.Number))
	}
	return nil
}

// flatWords writes text with single spaces.
func flatWords(s string) string { return strings.Join(strings.Fields(s), " ") }

// quotes says whether text has words, not telling case and spacing apart, and
// cutting no word or number in two.
func quotes(text, words string) bool {
	t, w := []rune(strings.ToLower(flatWords(text))), []rune(strings.ToLower(words))
	// joined says whether the runes on both sides of a place belong together.
	joined := func(i int) bool {
		at := func(j int) rune {
			if j < 0 || j >= len(t) {
				return ' '
			}
			return t[j]
		}
		word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
		point := func(r rune) bool { return r == '.' || r == ',' }
		a, b := at(i-1), at(i)
		return word(a) && word(b) ||
			unicode.IsDigit(a) && point(b) && unicode.IsDigit(at(i+1)) ||
			point(a) && unicode.IsDigit(b) && unicode.IsDigit(at(i-2))
	}
	for i := 0; i+len(w) <= len(t); i++ {
		if slices.Equal(t[i:i+len(w)], w) && !joined(i) && !joined(i+len(w)) {
			return true
		}
	}
	return false
}

// holdsNumber says whether words name n, in digits (2k is 2000) or as one to
// twenty.
func holdsNumber(words string, n float64) bool {
	for _, s := range saidNumberRE.FindAllString(strings.ToLower(words), -1) {
		v := float64(slices.Index(numberNames, s) + 1)
		if s[0] >= '0' && s[0] <= '9' {
			digits, k := strings.CutSuffix(s, "k")
			v, _ = strconv.ParseFloat(strings.ReplaceAll(digits, ",", ""), 64)
			if k {
				v *= 1000
			}
		}
		if v == n && v > 0 {
			return true
		}
	}
	return false
}

// startPlans answers the plan cards that stand open as auto mode comes on:
// switching it on says to go on without the owner. Call with f.mu held.
func (f *Factory) startPlans() {
	for _, it := range f.items {
		if d := runCard(it); d != nil && d.Kind == "plan" && f.autoAnswer(it, d) {
			d.To = ""
			f.seatCard(it)
			f.saveItem(it)
		}
	}
}
