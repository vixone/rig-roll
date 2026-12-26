package main

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestAFailedCommandsEndKeepsItsLettersWhole(t *testing.T) {
	s := &standin{}
	p := s.begin("run", 1, 0, nil)
	// The last 600 bytes start in the middle of a letter.
	out := strings.Repeat("ä", 400) + "a"
	body := `{"messages":[{"role":"user","content":"scaletest:run:w1"},{"role":"tool","content":` + strconv.Quote(out) + `}]}`
	s.complete(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)))
	got := p.output["w1"]
	if !utf8.ValidString(got) || len(got) != 599 {
		t.Errorf("valid %v, %d bytes", utf8.ValidString(got), len(got))
	}
}
