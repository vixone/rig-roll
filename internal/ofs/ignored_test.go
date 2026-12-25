package ofs

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// writeAll writes files into a folder, by slash path.
func writeAll(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// A 0.2.0 folder that loads is copied as it is, so its unused parts are
// found in the folder and not in the import's report.
func TestEachPartOfTheFolderThatIsNotUsedIsListed(t *testing.T) {
	src := t.TempDir()
	scorer := "---\nname: Quality\nworkers: [builder]\nsecrets: [JUDGE_KEY]\nlabels:\n  - {value: good, score: 1}\n  - {value: poor, score: 0}\npassingScore: 0.5\n---\nJudge.\n"
	writeAll(t, src, map[string]string{
		"factory.yaml": `schemaVersion: "0.2.0"
name: Full
codeForges: [github]
repositories:
  - {owner: acme, name: api, deferred: true}
secrets: [TOKEN]
mcpServers:
  tracker: {url: "https://user:hush@example.com"}
networkPolicy: {}
cloudProviders: {}
integrations: [{type: slack}]
workerDefaults:
  harness: {type: codex, model: x}
  runner: small
scorerDefaults: {model: judge}
blueprint:
  worker: lead
  start: {to: work}
  stages:
    work: {worker: builder, prompt: Do it., to: end}
`,
		"workers/lead/worker.md":                 "---\nworkerRole: foreman\nmodel: big\n---\nYou lead.\n",
		"workers/builder/worker.md":              "---\nharness: {type: claude-code}\nmcpServers:\n  db: {command: db}\nsecrets: []\nrequiredRepos: [{owner: acme, name: api}]\n---\nYou build.\n",
		"workers/builder/skills/deploy/SKILL.md": "Deploy.\n",
		"skills/github/SKILL.md":                 "Use gh.\n",
		"skills/github/scripts/run":              "true\n",
		"routers/cheap.yaml":                     "x: 1\n",
		"runners/small.yaml":                     "platform:\n  os: linux\n  linux:\n    dockerImage: golang\n",
		"automations/Nightly/automation.md":      "---\ntriggers:\n  - {provider: slack, event: message_dm}\n---\nRun.\n",
		"scorers/quality/scorer.md":              scorer,
	})
	if _, err := Load(src); err != nil {
		t.Fatal(err)
	}
	rep, f, _ := importFolder(t, src)
	if len(rep.Dropped) != 0 {
		t.Fatalf("the folder was converted: %q", rep.Dropped)
	}
	want := []string{
		"Runners (small) are not used. Every member runs where rig-roll runs.",
		"Automations (Nightly) are not run.",
		"Scorers (Quality) do not score any work.",
		"Skills (github, builder/deploy) are not given to the members.",
		"Routers (cheap) do not choose any model.",
		"MCP servers (tracker, worker builder) are not started.",
		"Secrets (TOKEN, scorer quality) are not passed on to the members.",
		"The network policy (whole team) is not applied.",
		"Integrations (slack) are not connected.",
		"Required repositories (worker builder) are not fetched.",
		"Code forges (github) are not used.",
		"Repositories (acme/api) are not fetched. The team works in its project folder.",
		"Scorer defaults (model) are not used.",
		"The model setting (worker lead) counts only when the team is made, and only if it names a model Pi offers, as provider/id. Settings > Members shows each member's model.",
		"The harness setting (worker defaults, worker builder) has no effect. Every member runs with Pi.",
		"The runner setting (worker defaults) has no effect. Every member runs where rig-roll runs.",
	}
	if !slices.Equal(f.Ignored, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(f.Ignored, "\n"), strings.Join(want, "\n"))
	}
}

// rig-roll's own folders ask for nothing it does not do, and neither does
// the 0.1 folder tree writes, with its "any" and "included" placeholders.
func TestRigRollsOwnTeamsHaveNothingIgnored(t *testing.T) {
	dirs := []string{"../../factory", tree(t, map[string]string{"builder": "workerRole: implement\n"})}
	templates, _ := filepath.Glob("../../templates/*/factory.yaml")
	if len(templates) < 3 {
		t.Fatalf("templates: %q", templates)
	}
	for _, m := range templates {
		dirs = append(dirs, filepath.Dir(m))
	}
	for _, dir := range dirs {
		f, err := Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(f.Ignored)+len(f.Warnings) != 0 {
			t.Errorf("%s: %q %q", dir, f.Ignored, f.Warnings)
		}
	}
}

// An empty network policy allows no network at all, so a converted folder's
// report names it although it holds nothing.
func TestAnEmptyNetworkPolicyIsReported(t *testing.T) {
	src := t.TempDir()
	writeAll(t, src, map[string]string{
		"factory.yaml":           "schemaVersion: v1alpha1\nname: Closed\nnetworkPolicy: {}\nsecrets: []\n",
		"workers/lead/worker.md": "---\nworkerRole: FOREMAN\n---\nYou lead.\n",
	})
	rep, _, _ := importFolder(t, src)
	if want := "The network policy is not used by rig-roll and was left out."; !slices.Equal(rep.Dropped, []string{want}) {
		t.Errorf("got %q", rep.Dropped)
	}
}
