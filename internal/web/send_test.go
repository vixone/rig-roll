package web

import (
	"encoding/pem"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"rigroll/internal/factory"
)

// The Lead's change of where merged work is sent waits for the owner's Yes,
// for the address the card names, and never names main or master.
func TestOnlyTheOwnerSaysWhereMergedWorkIsSent(t *testing.T) {
	e := startLead(t)
	ask := func(to string) map[string]any {
		return map[string]any{"action": "send_to", "sendTo": to, "reason": "so the work reaches your laptop"}
	}
	e.refused("team_settings", ask("rig-roll-work"), "no git address")
	git(t, e.f().Project, "remote", "add", "origin", "https://git.invalid/app.git")
	for _, to := range []string{"main", "master", " Main "} {
		e.refused("team_settings", ask(to), "Only the owner sends to "+strings.TrimSpace(to))
	}
	e.refused("team_settings", map[string]any{"action": "send_to", "reason": "x"}, "Give sendTo")
	e.refused("team_settings", ask("+work"), "is not a branch name")

	card := func(out string) string {
		m := regexp.MustCompile(`card (D-\d+)`).FindStringSubmatch(out)
		if m == nil || !strings.Contains(out, "Nothing is done until they answer") {
			t.Fatalf("no card: %s", out)
		}
		return m[1]
	}
	yes := func(d string) {
		if resp, b := e.do("POST", "/api/f/"+e.id+"/decisions/"+d, e.origin(), map[string]string{"answer": "yes"}, nil); resp.StatusCode != 200 {
			t.Fatalf("yes: %d %s", resp.StatusCode, b)
		}
	}
	d := card(e.lead("team_settings", ask("rig-roll-work")))
	if v := e.f().SendTo(); v.Branch != "" {
		t.Fatalf("on before the Yes: %+v", v)
	}
	e.refused("team_card", map[string]any{"action": "answer", "card": d, "answer": "yes", "reason": "x"}, "Only the owner answers it")
	yes(d)
	e.activity("On your Yes, the Lead set merged work to be sent to rig-roll-work at the git address")
	if v := e.f().SendTo(); v.Branch != "rig-roll-work" || v.Address != "https://git.invalid/app.git" {
		t.Fatalf("after the Yes: %+v", v)
	}
	if _, out := e.call("lead", "team_read", map[string]any{"what": "settings"}); !strings.Contains(out, "rig-roll-work") {
		t.Fatalf("team_read does not say where work goes: %s", out)
	}

	// The address changes before the Yes: the Yes was for the other one.
	d = card(e.lead("team_settings", ask("other")))
	git(t, e.f().Project, "remote", "set-url", "origin", "https://elsewhere.invalid/app.git")
	yes(d)
	e.activity("has changed since this was asked")
	if v := e.f().SendTo(); v.Branch != "rig-roll-work" {
		t.Fatalf("changed: %+v", v)
	}
}

// The page is the owner: it may name main, turn sending off and give a new
// key, which is kept where the old one was and never said back.
func TestThePageSetsWhereMergedWorkIsSent(t *testing.T) {
	e := startLead(t)
	git(t, e.f().Project, "remote", "add", "origin", "git@git.invalid:app.git")
	url := "/api/f/" + e.id + "/send"
	post := func(path string, body any, code int) string {
		resp, b := e.do("POST", path, e.origin(), body, nil)
		if resp.StatusCode != code {
			t.Fatalf("POST %s %v: %d %s", path, body, resp.StatusCode, b)
		}
		return string(b)
	}
	view := func() factory.SendView { return e.f().SendTo() }
	if v := view(); v.Branch != "" || !v.SSH {
		t.Fatalf("a new team: %+v", v)
	}
	post(url, map[string]any{}, 400)
	post(url, map[string]any{"branch": "main"}, 200)
	if v := view(); v.Branch != "main" {
		t.Fatalf("on: %+v", v)
	}
	const secret = "s3cretkeybody"
	key := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte(secret)}))
	if out := post(url+"/key", map[string]string{"deployKey": key}, 200); strings.Contains(out, "PRIVATE") {
		t.Fatalf("the answer holds the key: %s", out)
	}
	kept := filepath.Join(e.hub.Home(), "keys", e.id, "deploy-key")
	info, err := os.Stat(kept)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the key: %v %v", info, err)
	}
	post(url+"/key", map[string]string{}, 400)
	post(url, map[string]any{"branch": ""}, 200)
	if v := view(); v.Branch != "" {
		t.Fatalf("off: %+v", v)
	}
}
