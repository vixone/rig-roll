package web

// The one way a page request is answered: onTeam looks up the team, answer
// gives the error or the value (web.go).

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestEveryTeamRouteRefusesAnUnknownTeam(t *testing.T) {
	e := start(t)
	route := regexp.MustCompile(`HandleFunc\("([A-Z]+) ([^"]+)", s\.(?:onTeam|definition)\(`)
	param := regexp.MustCompile(`\{\w+\}`)
	files, _ := filepath.Glob("*.go")
	n := 0
	for _, p := range files {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		b, _ := os.ReadFile(p)
		for _, m := range route.FindAllStringSubmatch(string(b), -1) {
			n++
			path := param.ReplaceAllString(strings.Replace(m[2], "{id}", "nobody", 1), "x")
			resp, body := e.do(m[1], path, e.origin(), nil, nil)
			want := `{"error":"There is no running factory \"nobody\"."}` + "\n"
			if resp.StatusCode != http.StatusNotFound || string(body) != want {
				t.Errorf("%s %s: %d %s", m[1], path, resp.StatusCode, body)
			}
		}
	}
	if n < 56 {
		t.Fatalf("found only %d routes that look up a team", n)
	}
}

func TestAnswerGivesTheErrorOrTheValue(t *testing.T) {
	v := map[string]string{"result": "done"}
	for _, c := range []struct {
		err  error
		code int
		body string
	}{
		{errors.New("It did not work."), http.StatusConflict, `{"error":"It did not work."}`},
		{nil, http.StatusOK, `{"result":"done"}`},
	} {
		w := httptest.NewRecorder()
		answer(w, http.StatusConflict, v, c.err)
		if w.Code != c.code || w.Body.String() != c.body+"\n" || w.Header().Get("Content-Type") != "application/json" {
			t.Errorf("answer with %v: %d %s", c.err, w.Code, w.Body)
		}
	}
}
