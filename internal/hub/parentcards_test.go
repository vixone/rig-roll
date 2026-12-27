package hub

// A card of a team that was given work goes to the Lead that gave it (T-311).

import (
	"os"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
)

const crewTurn = "a team you gave work to"

// findCard is a team's open card that the match takes, or nils.
func findCard(t *testing.T, f *factory.Factory, match func(*factory.Decision) bool) (*factory.Item, *factory.Decision) {
	t.Helper()
	for _, s := range f.Items() {
		it := item(t, f, s.ID)
		for _, d := range it.Decisions {
			if d.Answer == "" && !d.Withdrawn && match(d) {
				return it, d
			}
		}
	}
	return nil, nil
}

// copyAt waits for the copy of another team's card in a team.
func copyAt(t *testing.T, f *factory.Factory) (it *factory.Item, d *factory.Decision) {
	t.Helper()
	waitFor(t, "the copy of the card", func() bool {
		it, d = findCard(t, f, func(d *factory.Decision) bool { return d.Kind == "crew" })
		return d != nil
	})
	return it, d
}

func cardByID(t *testing.T, f *factory.Factory, id string) *factory.Decision {
	t.Helper()
	for _, s := range f.Items() {
		for _, d := range item(t, f, s.ID).Decisions {
			if d.ID == id {
				return d
			}
		}
	}
	return &factory.Decision{}
}

// copies counts the copies a team ever had.
func copies(t *testing.T, f *factory.Factory) (n int) {
	t.Helper()
	for _, s := range f.Items() {
		for _, d := range item(t, f, s.ID).Decisions {
			if d.Kind == "crew" {
				n++
			}
		}
	}
	return n
}

// ask raises a question in a team and returns its card.
func ask(t *testing.T, f *factory.Factory, member, about string) string {
	t.Helper()
	if _, err := f.AskOwner(member, factory.CardWords{Question: "Which port?", Why: "Only you know.", Yes: "It goes on.", No: "It stays."}, []string{"The config has none."}, about); err != nil {
		t.Fatal(err)
	}
	_, d := findCard(t, f, func(d *factory.Decision) bool { return d.Question == "Which port?" })
	if d == nil {
		t.Fatal("no card")
	}
	return d.ID
}

// toOwner says that a card is on the owner's phone and "Waiting on you".
func toOwner(f *factory.Factory, card string) bool {
	phone, waits := false, false
	for _, c := range f.PhoneCards() {
		phone = phone || c.ID == card
	}
	for _, w := range f.Summary().Waiting {
		waits = waits || w.Decision == card
	}
	return phone && waits
}

// handedAsk is team A with a task at team B, which works on it and asks a
// question. A's Lead stays at its turn on the copy.
func handedAsk(t *testing.T, ruleForLead ...pitest.Rule) (h *Hub, a, b *factory.Factory, task, card, log string) {
	t.Helper()
	if ruleForLead == nil {
		ruleForLead = []pitest.Rule{{Match: crewTurn, Until: pitest.NewGate(t).File}}
	}
	rules := crewRules(0)
	rules[0].Until = pitest.NewGate(t).File // B stays at the work
	h, a, b = crewHub(t, false, append(ruleForLead, rules...))
	log = os.Getenv("FAKEPI_LOG")
	task = keptTask(t, a, "Build the parser")
	hand(t, h, task)
	waitFor(t, "B at the task", func() bool { return item(t, b, "T-1").Lane == "work" })
	return h, a, b, task, ask(t, b, "lead", "T-1"), log
}

// crewAsks is team A with the crew it made, its auto mode off: with it on, as a
// crew starts, the crew's own side settles the merge below itself.
func crewAsks(t *testing.T) (h *Hub, a, crew *factory.Factory) {
	t.Helper()
	h, _ = crewOwner(t, defined(t, true), append([]pitest.Rule{{Match: crewTurn, Until: pitest.NewGate(t).File}}, crewRules(0)...)...)
	out, err := h.MakeCrew("a", crewAsked)
	if err != nil {
		t.Fatal(err)
	}
	off := false
	if err := h.Factory(out.ID).PatchConfig(factory.ConfigPatch{Auto: &off}); err != nil {
		t.Fatal(err)
	}
	return h, h.Factory("a"), h.Factory(out.ID)
}

func TestTheLeadThatGaveTheWorkAnswersItsCard(t *testing.T) {
	_, a, b, task, card, log := handedAsk(t)
	it, d := copyAt(t, a)
	got := cardByID(t, b, card)
	if got.To != "parent" || got.Up != "A" {
		t.Fatalf("B's card: to %q, up %q", got.To, got.Up)
	}
	facts := strings.Join(d.Evidence, "\n")
	if it.Parent != task || d.To != "lead" || !strings.Contains(facts, "In B, on T-1") || !strings.Contains(facts, "The config has none.") {
		t.Fatalf("A's copy: parent %q, to %q, facts %q", it.Parent, d.To, facts)
	}
	if toOwner(b, card) || len(b.PhoneCards())+len(b.Summary().Waiting)+len(a.PhoneCards())+len(a.Summary().Waiting) != 0 {
		t.Fatal("the card reaches the owner")
	}
	waitFor(t, "A's Lead to get its turn", func() bool {
		s, _ := os.ReadFile(log)
		return strings.Contains(string(s), "waits on you: B, "+crewTurn+", asks: Which port?")
	})

	// A card of B's own work stays the owner's.
	own := keptTask(t, b, "Tidy up")
	if _, err := b.AskOwner("lead", factory.CardWords{Question: "Keep the old name?", Why: "Only you know.", Yes: "It goes on.", No: "It stays."}, nil, own); err != nil {
		t.Fatal(err)
	}
	if _, mine := findCard(t, b, func(d *factory.Decision) bool { return d.Question == "Keep the old name?" }); mine.To != "" {
		t.Fatalf("a card of B's own work went to %q", mine.To)
	}

	if _, err := a.LeadAnswer(d.ID, "other", "Use 8080.", false); err != nil {
		t.Fatal(err)
	}
	got = cardByID(t, b, card)
	if got.Answer != "other" || got.Text != "Use 8080." || got.By != "you" || got.ByName != "A's Lead" {
		t.Fatalf("B's card: %+v", got)
	}
	if mine := cardByID(t, a, d.ID); mine.Answer != "other" || mine.By != "lead" {
		t.Fatalf("A's copy: %+v", mine)
	}
	if err := b.Answer(card, "yes", ""); err == nil || !strings.Contains(err.Error(), "already answered by A's Lead") {
		t.Fatalf("a second answer: %v", err)
	}
	if n := copies(t, a); n != 1 {
		t.Fatalf("%d copies", n)
	}
}

func TestACardPassedOnReachesTheOwnerOnce(t *testing.T) {
	h, a, b, _, card, _ := handedAsk(t)
	_, d := copyAt(t, a)
	if _, err := a.LeadPass(d.ID, "Only you know the port"); err != nil {
		t.Fatal(err)
	}
	if !toOwner(a, d.ID) || len(b.PhoneCards())+len(b.Summary().Waiting) != 0 {
		t.Fatalf("after pass: A %+v, B %+v", a.PhoneCards(), b.PhoneCards())
	}
	if k := a.PhoneCards()[0].Kind; k != "B asks" {
		t.Fatalf("the phone calls it %q", k)
	}
	waitFor(t, "A's task to say the card waits for the owner", func() bool {
		return strings.Contains(item(t, a, "T-1").Summary, "waits for your answer")
	})
	h.handRound()
	if n := copies(t, a); n != 1 {
		t.Fatalf("%d copies", n)
	}
	// The crew's own page says it was passed on.
	waitFor(t, "B's card to say it was passed on", func() bool { return cardByID(t, b, card).Relayed })
	if got := item(t, b, "T-1"); strings.Contains(got.LaneWhy, "Lead") {
		t.Fatalf("B's task still says it waits on a Lead: %q", got.LaneWhy)
	}
	for _, s := range b.Items() {
		if s.ID == "T-1" && (s.Wait != "" || strings.Contains(s.PlaceText, "Lead")) {
			t.Fatalf("B's list: %+v", s)
		}
	}
	if err := a.Answer(d.ID, "yes", ""); err != nil {
		t.Fatal(err)
	}
	if got := cardByID(t, b, card); got.Answer != "yes" || got.By != "you" || got.ByName != "" {
		t.Fatalf("B's card: %+v", got)
	}
}

func TestTheOwnerAnswersOnTheCrewsPageFirst(t *testing.T) {
	h, a, b, _, card, _ := handedAsk(t)
	_, d := copyAt(t, a)
	if err := b.Answer(card, "no", ""); err != nil {
		t.Fatal(err)
	}
	h.handRound()
	mine := cardByID(t, a, d.ID)
	if mine.Answer != "no" || mine.By != "you" {
		t.Fatalf("A's copy: %+v", mine)
	}
	if _, err := a.LeadAnswer(d.ID, "yes", "", false); err == nil {
		t.Fatal("answered twice")
	}
}

func TestACardNobodyAnswersGoesToTheOwner(t *testing.T) {
	_, a, b, _, _, log := handedAsk(t, pitest.Rule{Match: crewTurn, Reply: "I will think."})
	_, d := copyAt(t, a)
	waitFor(t, "the copy to go to the owner", func() bool { return toOwner(a, d.ID) })
	s, _ := os.ReadFile(log)
	turns := 0
	for _, line := range strings.Split(string(s), "\n") {
		if strings.Contains(line, `"type":"prompt"`) && strings.Contains(line, "waits on you: B, ") {
			turns++
		}
	}
	if turns != 2 || len(b.PhoneCards()) != 0 {
		t.Fatalf("%d turns, B's phone %+v", turns, b.PhoneCards())
	}
}

func TestACardOfAParentOutlivesARestart(t *testing.T) {
	h, a, b, _, card, _ := handedAsk(t)
	home := h.opt.Home
	reopen := func() {
		t.Helper()
		h.Close()
		h = startHub(t, crewOptions(home))
		a, b = h.Factory("a"), h.Factory("b")
		h.handRound()
	}
	reopen() // maybe before the copy was made
	_, d := copyAt(t, a)
	reopen()
	_, again := copyAt(t, a)
	if again.ID != d.ID || again.To != "lead" || copies(t, a) != 1 || cardByID(t, b, card).To != "parent" {
		t.Fatalf("after a restart: %+v, %d copies", again, copies(t, a))
	}
	if _, err := a.LeadAnswer(d.ID, "yes", "", false); err != nil {
		t.Fatal(err)
	}
	reopen()
	if got := cardByID(t, b, card); got.Answer != "yes" || got.ByName != "A's Lead" || copies(t, a) != 1 || toOwner(b, card) {
		t.Fatalf("after the answer: %+v, %d copies", got, copies(t, a))
	}
}

func TestACardNoParentCanTakeIsTheOwners(t *testing.T) {
	for name, lose := range map[string]func(t *testing.T, h **Hub){
		"link gone": func(t *testing.T, h **Hub) {
			if err := (*h).RemoveLink((*h).Links()[0].ID); err != nil {
				t.Fatal(err)
			}
		},
		"team removed": func(t *testing.T, h **Hub) {
			if err := (*h).Remove("a"); err != nil {
				t.Fatal(err)
			}
		},
		"team held": func(t *testing.T, h **Hub) {
			home, project := (*h).opt.Home, (*h).Factory("a").Project
			(*h).Close()
			if _, err := factory.SetHeld(project, true); err != nil {
				t.Fatal(err)
			}
			*h = startHub(t, crewOptions(home))
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, a, b, _, card, _ := handedAsk(t)
			_, d := copyAt(t, a)
			lose(t, &h)
			b = h.Factory("b")
			waitFor(t, "B's card to reach the owner", func() bool { return toOwner(b, card) })
			if a = h.Factory("a"); a != nil && !a.Held() {
				waitFor(t, "A's copy to close", func() bool { return cardByID(t, a, d.ID).Withdrawn })
			}
			if err := b.Answer(card, "yes", ""); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestOnlyTheOwnerSaysYesPastTheCrew(t *testing.T) {
	_, a, crew := crewAsks(t)
	raise := func(action, question string) (string, *factory.Decision) {
		t.Helper()
		if _, err := crew.AskApproval(action, question, "It helps.", "{}", "It is done.", nil); err != nil {
			t.Fatal(err)
		}
		_, c := findCard(t, crew, func(d *factory.Decision) bool { return strings.HasSuffix(d.Question, question) })
		var d *factory.Decision
		waitFor(t, "the copy of "+question, func() bool {
			_, d = findCard(t, a, func(d *factory.Decision) bool { return d.Crew != nil && d.Crew.Card == c.ID })
			return d != nil
		})
		return c.ID, d
	}
	card, d := raise("links.add", "Add a link?")
	if _, err := a.LeadAnswer(d.ID, "yes", "", false); err == nil || !strings.Contains(err.Error(), "only the owner") {
		t.Fatalf("the Lead's Yes: %v", err)
	}
	if got := cardByID(t, crew, card); got.Answer != "" {
		t.Fatalf("answered: %+v", got)
	}
	if _, err := a.LeadAnswer(d.ID, "no", "", false); err != nil {
		t.Fatal(err)
	}
	if got := cardByID(t, crew, card); got.Answer != "no" || got.ByName != "A's Lead" {
		t.Fatalf("after No: %+v", got)
	}

	// Money for the crew is the parent's to give, with the sums in sight.
	card, d = raise(factory.ActMoney, "Raise the daily limit?")
	if facts := strings.Join(d.Evidence, "\n"); !strings.Contains(facts, "daily limit is $") {
		t.Fatalf("no sums: %q", facts)
	}
	if _, err := a.LeadAnswer(d.ID, "yes", "", false); err != nil {
		t.Fatal(err)
	}
	if got := cardByID(t, crew, card); got.Answer != "yes" || got.ByName != "A's Lead" {
		t.Fatalf("money: %+v", got)
	}
}

func TestAQuestionTheCrewsLeadPassesOnGoesToTheParent(t *testing.T) {
	_, a, crew := crewAsks(t)
	on := true
	if err := crew.PatchConfig(factory.ConfigPatch{Auto: &on}); err != nil {
		t.Fatal(err)
	}
	id := keptTask(t, crew, "Tidy up")
	card := ask(t, crew, "worker", id)
	if got := cardByID(t, crew, card); got.To != "lead" {
		t.Fatalf("the crew's Lead settles it first: to %q", got.To)
	}
	if _, err := crew.CardAnswer("lead", card, "owner", "I cannot tell"); err != nil {
		t.Fatal(err)
	}
	_, d := copyAt(t, a)
	if got := cardByID(t, crew, card); got.To != "parent" || toOwner(crew, card) {
		t.Fatalf("passed on: %+v", got)
	}
	if facts := strings.Join(d.Evidence, "\n"); !strings.Contains(facts, "I cannot tell") {
		t.Fatalf("facts %q", facts)
	}
}

func TestTheParentsLeadSetsTheNumbersOfACrewsPlan(t *testing.T) {
	g := handGoal(t)
	card := fileSplit(t, g.crew, g.split)
	_, d := copyAt(t, g.a)
	if d.Crew.Kind != "plan" || d.Plan == nil || d.To != "lead" || len(g.crew.PhoneCards())+len(g.a.PhoneCards()) != 0 {
		t.Fatalf("copy: %+v", d)
	}
	workers, limit := 2, 7.0
	if _, err := g.a.LeadAnswer(d.ID, "yes", "", false, factory.PlanAnswer{Workers: &workers, Cap: &limit}); err != nil {
		t.Fatal(err)
	}
	goal := item(t, g.crew, "T-1").Goal
	if got := cardByID(t, g.crew, card); got.ByName != "A's Lead" || got.Plan.Workers != 2 || goal.Cap != 7 {
		t.Fatalf("plan: %+v %+v, goal cap %v", got, got.Plan, goal.Cap)
	}
}

func TestTheParentsLeadMergesTheCrewsOwnWork(t *testing.T) {
	_, a, crew := crewAsks(t)
	id := keptTask(t, crew, "Build the parser")
	if _, err := crew.MoveLane("lead", id, factory.LaneWaiting, factory.HandMove{Seen: factory.LaneBacklog}); err != nil {
		t.Fatal(err)
	}
	_, d := copyAt(t, a)
	card := d.Crew.Card
	if d.Crew.Kind != "merge" || len(crew.PhoneCards())+len(crew.Summary().Waiting) != 0 {
		t.Fatalf("copy: %+v", d)
	}
	// The crew's tile says who it waits on.
	if line := crew.Summary().Activity; !strings.HasSuffix(line, "waiting on A's Lead.") {
		t.Fatalf("tile: %q", line)
	}
	if _, err := a.LeadAnswer(d.ID, "yes", "", false); err != nil {
		t.Fatal(err)
	}
	if got := cardByID(t, crew, card); got.Answer != "yes" || got.ByName != "A's Lead" {
		t.Fatalf("crew's card: %+v", got)
	}
	waitFor(t, "the merge", func() bool {
		return gitIn(t, crew.Project, "ls-tree", "--name-only", "HEAD", "parser.txt") == "parser.txt"
	})
}
