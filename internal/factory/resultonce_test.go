package factory

import (
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// fetched is a fetch_content call whose pages came back as pi-web-access says
// them in its structured result.
func fetched(urls ...map[string]any) map[string]any {
	return map[string]any{"name": "fetch_content", "args": map[string]any{}, "result": map[string]any{
		"content":           []any{map[string]any{"type": "text", "text": "ok"}},
		"structuredContent": map[string]any{"urls": urls},
	}}
}

// page is one address of such a result.
func page(url string, status int, err string) map[string]any {
	p := map[string]any{"url": url, "error": nil}
	if status != 0 {
		p["status"] = status
	}
	if err != "" {
		p["error"] = err
	}
	return p
}

// A finished research task shows its result once, without the checker's "met"
// lines, and rig-roll counts the pages that refused both members, each once.
// The phone gets that same result.
func TestAResearchResultShowsOnceAndCountsRefusedPages(t *testing.T) {
	dir := researchProject(t)
	rules := research(t)
	rules[0].Tools = []map[string]any{fetched(
		page("https://Shop.Example/x#top", 403, "HTTP 403: Forbidden"),
		// Met by the searcher alone, and not named in its hand-over.
		page("https://wall.example/", 200, "HTTP 200: Blocked by Cloudflare challenge page\n\nFallback options:"),
		page("https://gone.example/a", 404, "HTTP 404: Not Found"),
		page("https://slow.example/a", 0, "The operation was aborted"),
		page("https://ok.example/a", 200, ""),
	)}
	rules[1].Tools = []map[string]any{fetched(page("https://shop.example/x/", 429, "HTTP 429: Too Many Requests"))}
	pitest.Use(t, rules...)
	f := openTeam(t, dir)
	t.Cleanup(f.Close)
	v, err := f.AddSchedule(ScheduleChange{Text: ptr("Find a vacuum cleaner"), Kind: ptr(EveryDay), At: ptr("08:00"), Zone: ptr("Europe/Berlin")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.ChangeSchedule(v.ID, ScheduleChange{Send: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	id, err := f.RunSchedule(v.ID)
	if err != nil {
		t.Fatal(err)
	}
	it := finished(t, f, id)

	const line = "Pages that refused to be read: 2."
	var results, searcher int
	for _, b := range it.Blocks {
		if b.Result {
			results++
			if !strings.Contains(b.Text, line) || strings.Contains(b.Text, "1: met") || len(b.Files) != 1 {
				t.Errorf("the result: %+v", b)
			}
		} else if strings.Contains(b.Text, "Model A is the best") || strings.Contains(b.Text, "1: met") {
			t.Errorf("the checker's hand-over still shows: %+v", b)
		}
		if b.Who == "searcher" && strings.Contains(b.Text, "Found Model A") {
			searcher++
		}
	}
	if results != 1 || searcher != 1 {
		t.Fatalf("%d results, %d of the searcher: %+v", results, searcher, it.Blocks)
	}
	if got := theNews(t, f, 1)[0].Result; !strings.Contains(got, line) || strings.Contains(got, "1: met") {
		t.Errorf("the phone's result: %q", got)
	}
}

// A run that ended before the checker shows the searcher's text once, marked
// as not checked.
func TestAnUncheckedResultShowsOnce(t *testing.T) {
	dir := researchProject(t)
	pitest.Use(t)
	f := open(t, dir)
	it := &Item{ID: "T-9", Title: "x", Run: &Run{Stage: "search", From: "searcher", Handover: "Found A."},
		Blocks: []Block{{Who: "you", Text: "Find A"}, {Who: "searcher", Text: "Found A."}}}
	f.mu.Lock()
	f.writeResult(it)
	f.mu.Unlock()
	if len(it.Blocks) != 2 || !it.Blocks[1].Result || !strings.HasPrefix(it.Blocks[1].Text, "Not checked") || !strings.Contains(it.Blocks[1].Text, "Found A.") {
		t.Fatalf("%+v", it.Blocks)
	}
}
