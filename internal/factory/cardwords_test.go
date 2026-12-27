package factory

// Every card says what Yes and No do (8.11, T-388).

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"rigroll/internal/ofs"
	"rigroll/internal/pirun/pitest"
	"rigroll/internal/worktree"
)

// askWords are a member's card with the question q, for a test that needs a
// card and not its words.
func askWords(q string) CardWords {
	return CardWords{Question: q, Why: "Only you know.", Yes: "It goes on.", No: "It stays."}
}

// wantParts fails when a part is missing, too long or does not end as a
// sentence does.
func wantParts(t *testing.T, kind string, w CardWords) {
	t.Helper()
	for _, p := range []struct {
		name, text, ends string
		most             int
	}{
		{"question", w.Question, "?", questionMost},
		{"why", w.Why, ".?", whyMost},
		{"yes", w.Yes, ".", answerMost},
		{"no", w.No, ".", answerMost},
	} {
		n := utf8.RuneCountInString(p.text)
		if n == 0 || n > p.most || !strings.ContainsRune(p.ends, []rune(p.text + " ")[max(n-1, 0)]) {
			t.Errorf("%s: %s of %d characters (most %d): %q", kind, p.name, n, p.most, p.text)
		}
	}
}

// everyCard is each kind of card rig-roll raises, made with very long titles
// and names: the words as written, before any cut.
func everyCard() map[string][]CardWords {
	long := strings.Repeat("a very long name that goes on and on ", 8)
	f := &Factory{Name: long, def: &ofs.Factory{Blueprint: &ofs.Blueprint{Root: &ofs.Scope{}}}}
	it := &Item{ID: "T-12345", Title: long, Run: &Run{Base: long},
		Goal: &Goal{Pieces: make([]Piece, 12), PlanNumbers: PlanNumbers{Workers: 6, Cap: 1000.5}}}
	handed := &Item{ID: "T-12345", Title: long, Run: &Run{Base: long}, Goal: &Goal{},
		Origin: &Origin{Handed: true, FactoryName: long}}
	clashed := &Item{ID: "T-12345", Title: long, Run: &Run{Base: long}, Goal: &Goal{Clashed: []string{"a"}}}

	// A merge card with everything that can be said at once.
	merge := func(sends bool) CardWords {
		f := &Factory{}
		if sends {
			f.st.Send = new(send)
		}
		d := &Decision{Kind: "merge", Files: make([]worktree.FileChange, 1234), Check: &CheckResult{Error: "no"},
			Criteria: []Criterion{{Mark: markMet}, {}},
			Evidence: []string{"Warning: rewrote the branch's history.", "Warning: it did not run with the newest one.", "Warning: more."}}
		f.mergeWords(it, long, d)
		return d.words()
	}
	piece := func(again string) CardWords { return f.piecesWords(it, 12, again) }
	spent := 12345.25
	return map[string][]CardWords{
		"spend": {spendWords(long, spent, spent)},
		"limit": {f.visitWords(it, long)},
		"route": {
			routeWords(it, long, []string{long, long, "end"}[:1], "The Lead did not name a next stage."),
			routeWords(it, "start", []string{"build", "plan", "end"}, "The Lead did not name a next stage."),
			routeWords(it, long, []string{"end"}, "This team has no Lead to choose."),
		},
		"merge": {merge(false), merge(true),
			failedWords(it, long, "it is locked.")},
		"talk":     {talkWords(it)},
		"plan":     {planWords(it), planWords(&Item{ID: "T-1", Goal: &Goal{}})},
		"cap":      {capWords(it, spent, spent, spent), capWords(it, spent, spent, 0)},
		"goal":     {f.goalWords(it, "Its check fails."), f.goalWords(handed, "Its check fails."), f.goalWords(clashed, "It clashes.")},
		"pieces":   {piece(""), piece(long)},
		"hand":     {handWords(it, long, long), handWords(it, "you", long)},
		"lane":     {folderWords(it, long, "it is in use"), f.noPiecesWords(it), unaskedWords(it, long)},
		"damaged":  {damagedWords(1), damagedWords(1234)},
		"branches": {branchesWords(1), branchesWords(1234)},
		"diverged": {divergedWords(long, long)},
		"refused":  {refusedWords(long, "not allowed.")},
		"schedule": {scheduleWords(&Schedule{ID: "S-12345", Text: long, Failed: make([]string, 3)})},
		"fold":     {foldWords(long, long, 12)},
		"look":     {lookWords(0, 1234), lookWords(1234, 1), lookWords(1, 0)},
		"gate": {f.gateWords(it, long, long, false, "", ""), f.gateWords(it, long, long, true, "", ""),
			partsWords(it, 12)},
		"link": {
			LinkWords(long, "T-12345", long, long, "Look at it.", true),
			HandWords("T-12345", long, long, "Build it.", false),
			HandWords("T-12345", long, long, "Build it.", true),
		},
		"approve": {f.approveWords("change the daily limit to 20 USD", "the work needs it", "rig-roll does it now. You can set it back in Settings, Members, under Limits.")},
		"retro": {
			f.retroWords(retroProposal{Shows: "the check is slow.", Change: retroChange{Type: "task", Title: "Hub: make the check faster", Text: long}}),
			f.retroWords(retroProposal{Shows: "a rule is missing.", Change: retroChange{Type: "rule", Member: long, Text: long}}),
		},
		"ask":  {askWords("Keep the old name?")},
		"crew": {upWords(f)},
	}
}

// upWords are a card's words as a parent team gets them.
func upWords(f *Factory) CardWords {
	d := &Decision{Kind: "spend"}
	d.say(spendWords("Crew", 5, 5))
	u := f.upCard(&Item{ID: "T-1"}, d)
	return CardWords{u.Question, u.Why, u.Yes, u.No}
}

// raisedKinds are the kinds of card the code of this package can make.
func raisedKinds(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	add := func(at token.Position, fn string, e ast.Expr) {
		if l, ok := e.(*ast.BasicLit); ok {
			k, _ := strconv.Unquote(l.Value)
			kinds = append(kinds, k)
		} else if !slices.Contains([]string{"handCard", "askSend", "cardKind"}, fn) {
			t.Errorf("%s: a card's kind that is not written out; this test cannot see it", at)
		}
	}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			fn := ""
			if d, ok := decl.(*ast.FuncDecl); ok {
				fn = d.Name.Name
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.CompositeLit:
					if id, ok := n.Type.(*ast.Ident); ok && id.Name == "Decision" {
						for _, el := range n.Elts {
							if kv, ok := el.(*ast.KeyValueExpr); ok && kv.Key.(*ast.Ident).Name == "Kind" {
								add(fset.Position(kv.Pos()), fn, kv.Value)
							}
						}
					}
				case *ast.CallExpr:
					if s, ok := n.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "handCard" {
						add(fset.Position(n.Pos()), "", n.Args[1])
					} else if ok && s.Sel.Name == "askSend" {
						add(fset.Position(n.Pos()), "", n.Args[0])
					}
				case *ast.CaseClause:
					if fn == "cardKind" {
						for _, e := range n.List {
							add(fset.Position(e.Pos()), fn, e)
						}
					}
				}
				return true
			})
		}
	}
	slices.Sort(kinds)
	return slices.Compact(kinds)
}

func TestEveryKindOfCardSaysWhatYesAndNoDo(t *testing.T) {
	cards := everyCard()
	for kind, all := range cards {
		for _, w := range all {
			wantParts(t, kind, w)
		}
	}
	kinds := raisedKinds(t)
	for _, k := range kinds {
		if cards[k] == nil {
			t.Errorf("the kind %q has no card in everyCard: give it a question, why, Yes and No", k)
		}
	}
	if len(kinds) != len(cards) {
		t.Errorf("the code makes %v; everyCard has %d kinds", kinds, len(cards))
	}
	// Yes names what cannot be undone, whatever else it warns of.
	for _, w := range cards["merge"][:2] {
		if !strings.HasSuffix(w.Yes, "no undo.") && !strings.HasSuffix(w.Yes, "cannot undo that.") || !strings.Contains(w.Yes, "history rewritten") {
			t.Errorf("merge Yes: %q", w.Yes)
		}
		if !strings.HasSuffix(w.Why, "1 of 2 criteria are met.") {
			t.Errorf("merge why: %q", w.Why)
		}
	}
}

func TestAMembersCardNeedsEveryPartInItsLimit(t *testing.T) {
	f := &Factory{}
	for _, c := range []struct {
		w    CardWords
		says []string
	}{
		{CardWords{Question: "Keep it?", Why: "Two use it.", Yes: "It stays."}, []string{"give no"}},
		{CardWords{Question: "Keep it?"}, []string{"give why", "give yes", "give no"}},
		{CardWords{Question: strings.Repeat("é", 121), Why: "w.", Yes: "y.", No: "n."}, []string{"cut question to 120 characters (it has 121)"}},
		{CardWords{Question: "q?", Why: strings.Repeat("w", 201), Yes: strings.Repeat("y", 151), No: "n."}, []string{"cut why to 200", "cut yes to 150"}},
	} {
		// Refused before the member is looked up, so no card can be raised.
		_, err := f.AskOwner("builder", c.w, nil, "T-1")
		if err == nil || !strings.HasPrefix(err.Error(), "No card was raised: ") || !strings.HasSuffix(err.Error(), ", then ask again.") {
			t.Fatalf("%+v: %v", c.w, err)
		}
		for _, s := range c.says {
			if !strings.Contains(err.Error(), s) {
				t.Errorf("%v does not say %q", err, s)
			}
		}
	}
	if err := (CardWords{strings.Repeat("é", 120), strings.Repeat("w", 200), strings.Repeat("y", 150), "n"}).check(); err != nil {
		t.Errorf("at the limits: %v", err)
	}
}

// A card raised before the update has none of the parts: it still shows and
// can be answered.
func TestACardFromBeforeTheUpdateStillShowsAndIsAnswered(t *testing.T) {
	dir := project(t, linear, "analyst:spec", "builder:implement")
	pitest.Use(t)
	f := open(t, dir)
	out, err := f.AskOwner("builder", askWords("Keep the old name?"), []string{"Two callers use it."}, newTask(f, "Name"))
	if err != nil {
		t.Fatal(err, out)
	}
	f.mu.Lock()
	for _, c := range f.openCards() {
		c.d.Why, c.d.Yes, c.d.No = "", "", ""
		f.saveItem(c.item)
	}
	f.mu.Unlock()
	f.Close()
	f = open(t, dir)
	cards := f.PhoneCards()
	if len(cards) != 1 || cards[0].Question != "Keep the old name?" || cards[0].Why+cards[0].Yes+cards[0].No != "" {
		t.Fatalf("%+v", cards)
	}
	if err := f.Answer(cards[0].ID, "yes", ""); err != nil || len(f.PhoneCards()) != 0 {
		t.Fatal(err, f.PhoneCards())
	}
}

// The send-back count finds a route card by its question.
func TestARouteCardIsKnownInAMovesReason(t *testing.T) {
	it := &Item{ID: "T-3", Title: "Fix it"}
	for _, choices := range [][]string{{"build"}, {"end"}, {"review", "end"}} {
		if q := routeWords(it, "review", choices, "Why.").Question; !asksRoute("Waiting on the Lead: " + q) {
			t.Errorf("not known as a route card: %s", q)
		}
	}
}

// A gate whose prompt tells the Lead what to do is no question for the owner.
func TestAGateAsksAQuestionWhenTheLeadWroteNone(t *testing.T) {
	q, _, _, err := parseGate("Fine.\nASK: yes", ofs.Gate{Name: "plan-approval", Prompt: "Show the owner the plan."})
	if err != nil {
		t.Fatal(err)
	}
	w := (&Factory{}).gateWords(&Item{ID: "T-1", Title: "Fix it"}, "understand", "plan-approval", true, "", q)
	if w.Question != "Pass the gate “plan-approval” on T-1 “Fix it”?" {
		t.Errorf("asks %q", w.Question)
	}
}
