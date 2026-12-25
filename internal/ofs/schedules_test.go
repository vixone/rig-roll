package ofs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A folder that is converted keeps its cron automations, with their prompts.
func TestAConvertedFolderKeepsItsCronTimes(t *testing.T) {
	src := filepath.Join(t.TempDir(), "team")
	for name, text := range map[string]string{
		"factory.yaml":                      "schemaVersion: v1alpha1\nname: Night\nrepositories: []\nworkerDefaults: {}\n",
		"workers/lead/worker.md":            "---\nworkerRole: foreman\n---\nLead.\n",
		"automations/nightly/automation.md": "---\nworker: lead\ntriggers:\n  - provider: schedule\n    event: cron_fired\n    schedule: {cron: \"@daily\"}\n---\nSweep.\n",
		"automations/hook/automation.md":    "---\ntriggers:\n  - {provider: slack, event: message_dm}\n---\nAnswer.\n",
	} {
		file := filepath.Join(src, name)
		os.MkdirAll(filepath.Dir(file), 0o755)
		os.WriteFile(file, []byte(text), 0o644)
	}
	dst := filepath.Join(t.TempDir(), "made")
	report, err := Import(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	f, err := Load(dst)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Crons) != 1 || f.Crons[0].Line != "@daily" || f.Crons[0].Text != "Sweep." || f.Crons[0].Zone != "" {
		t.Fatalf("crons: %+v", f.Crons)
	}
	dropped := strings.Join(report.Dropped, "\n")
	if !strings.Contains(dropped, "Automations (hook)") || !strings.Contains(dropped, `Automation "nightly": only its cron times`) {
		t.Fatalf("report: %s", dropped)
	}
}
