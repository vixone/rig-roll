package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

func TestMain(m *testing.M) { pitest.Main(m) }

// The Builder's turn is a write, a commit, a note and then words; Pi sends a
// message's text as a string or as parts.
func TestTheStandInWorksTheBuildStage(t *testing.T) {
	brief := `# T-1\n\nStage \"build\" of the blueprint, recorded as S-2. Work on the branch rig-roll/T-1-x in /projects/demo/.rig-roll/tasks/T-1 and commit your changes there.`
	msgs := []string{`{"role":"system","content":"You are the Builder."}`, `{"role":"user","content":[{"type":"text","text":"` + brief + `"}]}`}
	for _, want := range []string{
		`"name":"write"`,
		`git add parser.txt`,
		`"name":"note_add"`,
		`"finish_reason":"stop"`,
	} {
		if got := post(t, msgs); !strings.Contains(got, want) || !strings.HasSuffix(got, "data: [DONE]\n\n") {
			t.Fatalf("after %d messages: no %s in %s", len(msgs), want, got)
		}
		msgs = append(msgs, `{"role":"tool","content":"ok"}`)
	}
	if got := post(t, []string{`{"role":"user","content":"Stage \"review\" of the blueprint"}`}); !strings.Contains(got, `VERDICT: ready`) {
		t.Fatalf("review: %s", got)
	}
}

func post(t *testing.T, msgs []string) string {
	body := `{"messages":[` + strings.Join(msgs, ",") + `]}`
	if !json.Valid([]byte(body)) {
		t.Fatalf("bad request: %s", body)
	}
	w := httptest.NewRecorder()
	complete(w, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body)))
	return w.Body.String()
}
