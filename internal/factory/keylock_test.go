package factory

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// A hub that answers only with its key still holds its teams.
func TestAKeyedHubHoldsItsLock(t *testing.T) {
	for challenge, held := range map[string]bool{Challenge: true, `Bearer realm="other"`: false, "": false} {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("WWW-Authenticate", challenge)
			http.Error(w, `{"error":"no"}`, http.StatusUnauthorized)
		}))
		if got := answers(ts.URL); got != held {
			t.Errorf("%q: %v, want %v", challenge, got, held)
		}
		ts.Close()
	}
}
