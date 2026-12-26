package web

import (
	"net/http"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

// task_edit's criteria and reason reach the factory (T-300). T-1 is not
// there, so the answer says which of the two it missed.
func TestCriteriaPassThroughTheTool(t *testing.T) {
	e := start(t)
	pitest.Use(t)
	fid := e.create("Criteria")
	for want, body := range map[string]map[string]any{
		"Say why":     {"id": "T-1", "criteria": []string{"a"}},
		"There is no": {"id": "T-1", "criteria": []string{"a"}, "reason": "cut short"},
	} {
		if code, out := e.tool(fid, "lead", "task_edit", body); code != http.StatusConflict || !strings.Contains(out, want) {
			t.Errorf("%v: %d %s, want %q", body, code, out, want)
		}
	}
}
