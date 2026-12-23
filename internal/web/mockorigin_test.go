package web

import (
	"net/http"
	"testing"
)

// A mock page in Docker is on a published port of its own, so it is another
// origin than the hub's page and cannot change anything in the hub.
func TestAMockPageCannotActAsTheHubsPage(t *testing.T) {
	e := start(t)
	e.srv.AllowHost = "127.0.0.1:4600"
	body := map[string]string{"name": "x", "project": e.project(), "template": "starter"}
	for _, origin := range []string{"http://127.0.0.1:4610", "http://localhost:4610", "http://localhost:4611"} {
		if resp, b := e.hostDo("POST", "/api/factories", "127.0.0.1:4600", origin, body); resp.StatusCode != http.StatusForbidden {
			t.Errorf("Origin %q: status %d %s, want 403", origin, resp.StatusCode, b)
		}
	}
}
