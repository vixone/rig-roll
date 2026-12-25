package web

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"rigroll/internal/chat"
	"rigroll/internal/chat/telegram"
	"rigroll/internal/chat/telegram/standin"
	"rigroll/internal/pirun/pitest"
)

// A task written on the phone goes in line, how the teams stand is answered
// without a member, and the end of the task comes back.
func TestATaskFromThePhoneAndItsReport(t *testing.T) {
	e := withPhone(t)
	gate := pitest.NewGate(t)
	pitest.Use(t, pitest.Rule{Match: "Count the pages", Reply: "Twelve pages.", Until: gate.File})
	t.Cleanup(gate.Open)
	id := e.create("Alpha")
	e.api("PUT", "/api/chat/token", map[string]string{"token": secretToken})
	_, st, _ := e.api("POST", "/api/chat/code", nil)
	e.tg.Say(standin.From{Text: "/start " + st.Code})
	e.until("the pairing", func() bool { return len(e.tg.Sent()) == 1 })
	said := func(n int) string {
		e.until("an answer", func() bool { return len(e.tg.Sent()) > n })
		return e.tg.Sent()[n].Text
	}
	e.tg.Say(standin.From{Text: "/status"})
	if got := said(1); !strings.Contains(got, "Alpha: 0 tasks running, 0 cards wait on you") || !strings.Contains(got, "Spent today: $") {
		t.Fatalf("status: %q", got)
	}
	e.tg.Say(standin.From{Text: "/task Count the pages"})
	if got := said(2); got != "T-1 is in line for Alpha." {
		t.Fatalf("task: %q", got)
	}
	f := e.hub.Factory(id)
	e.until("the team to take the task", func() bool { return len(f.Items()) == 1 })
	// Stopped on the page: the phone hears of it.
	var item struct{ Lane string }
	_, body := e.do("GET", "/api/f/"+id+"/items/T-1", "", nil, nil)
	json.Unmarshal(body, &item)
	if resp, b := e.do("POST", "/api/f/"+id+"/items/T-1/lane", e.origin(), map[string]any{"lane": "stopped", "seen": item.Lane, "sure": true}, nil); resp.StatusCode != 200 {
		t.Fatalf("stop: %d %s", resp.StatusCode, b)
	}
	if got := said(3); !strings.Contains(got, "Alpha: T-1 Count the pages") || !strings.Contains(got, "stopped") {
		t.Fatalf("report: %q", got)
	}
	if resp, b := e.do("PUT", "/api/chat/reports", e.origin(), map[string]any{"which": "some"}, nil); resp.StatusCode != 409 {
		t.Fatalf("any word: %d %s", resp.StatusCode, b)
	}
	if code, st, msg := e.api("PUT", "/api/chat/reports", map[string]string{"which": "all"}); code != 200 || st.Reports != "all" {
		t.Fatalf("reports: %d %+v %q", code, st, msg)
	}
}

// "Send me the result" needs a phone, on the page and for the Lead.
func TestSendMeTheResultNeedsAPhone(t *testing.T) {
	e := startLead(t)
	tg := standin.New()
	ts := httptest.NewServer(tg)
	t.Cleanup(ts.Close)
	b, err := chat.New(chat.Options{Home: e.hub.Home(), Teams: e.hub, Service: telegram.New(ts.URL), Retry: 5 * time.Millisecond, Log: func(string) {}})
	if err != nil {
		t.Fatal(err)
	}
	e.srv.Chat = b
	b.Start()
	t.Cleanup(b.Close)
	base := "/api/f/" + e.id
	const first = "Pair your phone first: All factories, Phone."
	add := map[string]any{"action": "add", "text": "Find offers", "kind": "daily", "at": "08:00", "reason": "you asked"}
	e.lead("team_schedule", add)
	add["send"] = true
	e.refused("team_schedule", add, first)
	e.refused("team_schedule", map[string]any{"action": "switch", "id": "SC-1", "send": true, "reason": "r"}, first)
	for _, try := range [][]string{{"POST", base + "/schedules"}, {"PATCH", base + "/schedules/SC-1"}} {
		if resp, body := e.do(try[0], try[1], e.origin(), map[string]any{"text": "x", "kind": "daily", "at": "09:00", "send": true}, nil); resp.StatusCode != 400 || !strings.Contains(string(body), first) {
			t.Fatalf("%s: %d %s", try[0], resp.StatusCode, body)
		}
	}
	listed := func(paired, send bool) {
		t.Helper()
		_, body := e.do("GET", base+"/schedules", "", nil, nil)
		var list struct {
			Paired    bool
			Schedules []struct{ Send bool }
		}
		if err := json.Unmarshal(body, &list); err != nil || list.Paired != paired || len(list.Schedules) != 1 || list.Schedules[0].Send != send {
			t.Fatalf("GET: %v %s", err, body)
		}
	}
	listed(false, false)

	if err := b.SetToken(t.Context(), secretToken); err != nil {
		t.Fatal(err)
	}
	if err := b.NewCode(); err != nil {
		t.Fatal(err)
	}
	tg.Say(standin.From{Text: b.Status().Code})
	deadline := time.Now().Add(15 * time.Second)
	for !b.Paired() {
		if time.Now().After(deadline) {
			t.Fatal("not paired")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := e.lead("team_schedule", map[string]any{"action": "switch", "id": "SC-1", "send": true, "reason": "r"}); !strings.Contains(got, "goes to the owner's phone") {
		t.Fatalf("switch: %s", got)
	}
	listed(true, true)
	// Off again without a phone too.
	if err := b.Unpair(); err != nil {
		t.Fatal(err)
	}
	e.lead("team_schedule", map[string]any{"action": "switch", "id": "SC-1", "send": false, "reason": "r"})
	listed(false, false)
}
