package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The New factory window shows each member's model and, with several
// providers, a choice of one; what it shows is what Launch asks for.
func TestThePageShowsTheModelsBeforeLaunch(t *testing.T) {
	src := pageScript(t)
	js := tagJS + fn(t, src, "titleCase") + fn(t, src, "nfProvider") + fn(t, src, "nfPath") + fn(t, src, "seatPreview") + `
const S = { nf: { provider: '', seats: null, seatsKey: '' } };
let ask = null; function soon(k, f) { ask = f; }
function render() {}
const asked = [];
async function api(m, p, body) { asked.push(p + ' ' + JSON.stringify(body)); return { provider: 'anthropic', makers: [{ key: 'anthropic', name: 'Anthropic' }, { key: 'chatgpt', name: 'ChatGPT' }], seats: [{ name: 'lead', words: 'Latest Opus (now 5.6)', model: 'anthropic/claude-opus-5-6' }] }; }
(async () => {
  const before = seatPreview({ template: 'starter' });
  await ask(); ask = null;
  const out = String(seatPreview({ template: 'starter' }));
  console.log([before === null, ask === null, nfProvider(), /Latest Opus \(now 5.6\)/.test(out), /Anthropic/.test(out) && /ChatGPT/.test(out), asked[0]].join('|'));
})();
`
	want := `true|true|anthropic|true|true|/api/factories/preview {"template":"starter"}`
	if got := node(t, js); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	for _, want := range []string{"provider: nfProvider()", "seatPreview({ chat: bd.chat.id", "m.latest || shortModel(m.model)", "!(b.line && m.line)"} {
		if !strings.Contains(src, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
}

// A team from a git address has no folder yet: its preview takes neither the
// folder typed before, the proposal's folder, nor the token.
func TestThePreviewOfAGitTeamLooksAtNoFolder(t *testing.T) {
	js := tagJS + fn(t, pageScript(t), "titleCase") + fn(t, pageScript(t), "nfPath") + fn(t, pageScript(t), "seatPreview") + `
const S = { nf: { from: 'git', provider: '', seats: null, seatsKey: '' } };
let ask = null; function soon(k, f) { ask = f; }
function render() {}
const asked = [];
async function api(m, p, body) { asked.push(JSON.stringify(body)); return { makers: [], seats: [] }; }
(async () => {
  const shown = async (from) => { S.nf.from = from; S.nf.seatsKey = ''; seatPreview({ template: 'starter', project: '/typed/before' }); await ask(); return /team of its own/.test(String(seatPreview({ template: 'starter', project: '/typed/before' }))); };
  const git = await shown('git'), folder = await shown('folder');
  console.log([asked[0], git, folder].join('|'));
})();
`
	// The line under Models says the repository's own team would win.
	if got, want := node(t, js), `{"template":"starter","project":"","git":"clone"}|true|false`; got != want {
		t.Errorf("the page asks %s, want %s", got, want)
	}

	e, b := startBuilder(t)
	c, _ := b.Open("factory")
	folder := e.project()
	resp, out := e.do("POST", "/api/builder/tool/propose_factory", "", map[string]any{"name": "A", "folder": folder, "template": "starter"},
		map[string]string{"Authorization": "Bearer builder-secret", "X-Rigroll-Chat": c.ID})
	if resp.StatusCode != 200 {
		t.Fatalf("propose: %d %s", resp.StatusCode, out)
	}
	// A definition in that folder which cannot be read shows who looks there.
	def := filepath.Join(folder, ".rig-roll", "factory")
	if err := os.MkdirAll(def, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(def, "factory.yaml"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	preview := func(body map[string]string) int {
		resp, _ := e.do("POST", "/api/factories/preview", e.origin(), body, nil)
		return resp.StatusCode
	}
	if a, g := preview(map[string]string{"chat": c.ID}), preview(map[string]string{"chat": c.ID, "git": "clone"}); a != 400 || g != 200 {
		t.Errorf("preview: %d for the folder, %d for a git address", a, g)
	}
}
