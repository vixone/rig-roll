package web

import (
	"encoding/json"
	"strings"
	"testing"

	"rigroll/internal/store"
)

// teamIDs is the order /api/hub lists this computer's teams and the server's.
func (e *env) teamIDs() (here, far string) {
	e.t.Helper()
	h, _ := e.hubView("")
	var a, b []string
	for _, f := range h.Factories {
		a = append(a, f.ID)
	}
	for _, s := range h.Servers {
		for _, raw := range s.Factories {
			var f struct{ ID string }
			json.Unmarshal(raw, &f)
			b = append(b, f.ID)
		}
	}
	return strings.Join(a, " "), strings.Join(b, " ")
}

func (e *env) move(id, before string) int {
	e.t.Helper()
	resp, _ := e.do("POST", "/api/factories/move", e.origin(), map[string]string{"id": id, "before": before}, nil)
	return resp.StatusCode
}

func TestAFactoryMovesHereAndWithinAServer(t *testing.T) {
	laptop, server, tun, key := pair(t)
	laptop.create("Two")
	server.hubCreate("Far two")
	server.hubCreate("Far three")
	if code, why := laptop.connect("Lab", tun.ts.URL, key); code != 200 {
		t.Fatal(code, why)
	}
	laptop.waitServer("ok")
	if code := laptop.move("team", ""); code != 200 {
		t.Fatal(code)
	}
	for _, m := range [][2]string{{"lab~team", ""}, {"lab~far-three", "lab~far-two"}} {
		if code := laptop.move(m[0], m[1]); code != 200 {
			t.Fatal(m, code)
		}
	}
	if here, far := laptop.teamIDs(); here != "two team" || far != "far-three far-two team" {
		t.Fatalf("here %q, the server %q", here, far)
	}
	// The server is not asked and keeps its own order.
	var own []string
	for _, f := range server.srv.Hub.Overview().Factories {
		own = append(own, f.ID)
	}
	if got := strings.Join(own, " "); got != "team far-two far-three" || tun.got("POST /api/factories/move") {
		t.Fatal("the server:", got)
	}
	for _, bad := range [][2]string{{"team", "lab~team"}, {"lab~team", "far~team"}, {"lab~team", "lab~gone"}, {"lab~team", "lab~team"}, {"team", "gone"}, {"", ""}, {"lab~gone", ""}} {
		if code := laptop.move(bad[0], bad[1]); code != 400 {
			t.Error(bad, code)
		}
	}
	// The order is kept with the server, also through a change of it.
	if resp, b := laptop.do("PATCH", "/api/servers/lab", laptop.origin(), map[string]string{"name": "Shed", "url": tun.ts.URL, "key": key}, nil); resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode, string(b))
	}
	laptop.waitServer("ok")
	if _, far := laptop.teamIDs(); far != "far-three far-two team" {
		t.Fatal("after a change:", far)
	}
	var kept serversFile
	if _, err := store.ReadJSON(laptop.srv.serversPath(), &kept); err != nil || len(kept.Servers) != 1 || strings.Join(kept.Servers[0].Order, " ") != "far-three far-two team" {
		t.Fatal("saved:", kept, err)
	}
	// A new team on the server still comes last.
	server.hubCreate("Far four")
	wait(t, "last", func() bool { _, far := laptop.teamIDs(); return far == "far-three far-two team far-four" })
}
