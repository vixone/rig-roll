package factory

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

// The "Tell the Lead" bar. Every HTML page the mock site serves gets, as
// it is served, a small bar at the bottom: a text box, Send, and one
// "Pick A" button per data-pick mark in the page. The file on disk stays
// as the Lead wrote it.
//
// Route: the bar posts to its own origin, POST /__rigroll/say on the mock
// site's port (127.0.0.1, a port of its own). That handler, in this
// process, puts the owner's words in the Lead's queue. The hub's own
// page, port, routes, Host and Origin checks and content policy are not
// touched. The handler takes a request only when its Host is the mock
// site's, its Origin is exactly the mock site's (http://127.0.0.1:<port>
// or http://localhost:<port>), it carries the site's token in the header
// X-RigRoll-Token (which a page elsewhere cannot send without a CORS
// preflight the site never answers), its body is JSON of at most 8 KB,
// and it names a page that is in the mocks folder.

// mockRoute is the bar's address on the mock site; nothing under it is
// read from disk.
const mockRoute = "/__rigroll/"

// mockSayMost is the largest body the bar may send.
const mockSayMost = 8 << 10

// mockBarWords tell the Lead how to mark choices and how the owner's
// answers come. The design tool's description and factory/workers/lead
// say the same words.
const mockBarWords = "Mark each choice on a page with data-pick=\"A\", data-pick=\"B\" and so on; every mock page has a \"Tell the Lead\" bar at the bottom with a box, Send and one \"Pick A\" button per mark, and what the owner sends there reaches you as his own message (\"On the mock topbar.html: …\" or \"Picked A on topbar.html\"), so you need not poll for it. The mock stops by itself 10 minutes after its last use once an option is picked, and 2 hours after when none is; design start or open shows the page again."

// pickOnIndexOnly is what design start says when it could not set up
// impeccable's pick-on-page mode for every page.
const pickOnIndexOnly = "impeccable's pick-on-page is on for index.html only; use the bar's buttons on this page."

func newToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// isPage says whether a name is an HTML page.
func isPage(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".html", ".htm":
		return true
	}
	return false
}

// servePage serves an HTML page of the mocks folder with the bar added,
// and says whether it did; everything else is left to the file server.
func servePage(w http.ResponseWriter, r *http.Request, dir, token string) bool {
	name := path.Clean("/" + r.URL.Path)
	if strings.HasSuffix(r.URL.Path, "/") {
		name = path.Join(name, "index.html")
	}
	if !isPage(name) {
		return false
	}
	fh, err := http.Dir(dir).Open(name)
	if err != nil {
		return false
	}
	defer fh.Close()
	st, err := fh.Stat()
	if err != nil || st.IsDir() {
		return false
	}
	raw, err := io.ReadAll(io.LimitReader(fh, 16<<20))
	if err != nil {
		return false
	}
	out := withBar(raw, strings.TrimPrefix(name, "/"), token)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(out)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		w.Write(out)
	}
	return true
}

// withBar puts the bar into the page.
func withBar(page []byte, name, token string) []byte {
	return BeforeBodyEnd(page, barHTML(name, token))
}

// BeforeBodyEnd puts add before the page's last </body>, or at its end.
func BeforeBodyEnd(page []byte, add string) []byte {
	i := bytes.LastIndex(bytes.ToLower(page), []byte("</body>"))
	if i < 0 {
		return append(append([]byte{}, page...), add...)
	}
	out := make([]byte, 0, len(page)+len(add))
	out = append(out, page[:i]...)
	out = append(out, add...)
	return append(out, page[i:]...)
}

// barHTML is the bar: its own elements, style and script, in a shadow
// root so the page's style does not reach it; page text goes in as text.
// The id around it tells impeccable's picker the bar is not to be picked,
// or the picker takes the presses on it.
func barHTML(name, token string) string {
	cfg, _ := json.Marshal(map[string]string{"page": name, "token": token, "route": mockRoute + "say"})
	return strings.Replace(barTemplate, "RIGROLL_CFG", string(cfg), 1)
}

const barTemplate = `<div id="rigroll-bar-space" style="height:64px"></div>
<div id="impeccable-live-skips-rigroll"><div id="rigroll-bar" style="position:fixed;left:0;right:0;bottom:0;z-index:2147483647"></div></div>
<script>
(function () {
  var RR = RIGROLL_CFG;
  var host = document.getElementById("rigroll-bar");
  if (!host) return;
  var root = host.attachShadow ? host.attachShadow({ mode: "open" }) : host;
  var css = document.createElement("style");
  css.textContent = ":host{all:initial}" +
    ".bar{display:flex;gap:8px;align-items:center;flex-wrap:wrap;padding:10px 14px;background:#1f2328;color:#f3f4f6;font:14px/1.3 system-ui,-apple-system,Segoe UI,sans-serif;box-shadow:0 -2px 8px rgba(0,0,0,.25)}" +
    ".lbl{font-weight:600;white-space:nowrap}" +
    "input{flex:1 1 280px;min-width:180px;padding:7px 9px;border-radius:6px;border:1px solid #555;background:#fff;color:#111;font:inherit}" +
    "button{padding:7px 12px;border-radius:6px;border:1px solid #888;background:#f3f4f6;color:#111;font:inherit;cursor:pointer}" +
    "button.pick{background:#dbeafe;border-color:#93c5fd}" +
    "button:disabled{opacity:.6;cursor:default}" +
    ".done{flex-basis:100%;padding:8px 10px;border-radius:6px;background:#dcfce7;color:#14532d;font-weight:600;overflow-wrap:anywhere}" +
    ".done:empty{display:none}";
  root.appendChild(css);
  var bar = document.createElement("div");
  bar.className = "bar";
  bar.setAttribute("role", "region");
  bar.setAttribute("aria-label", "Tell the Lead");
  var done = document.createElement("div");
  done.className = "done";
  done.setAttribute("role", "status");
  bar.appendChild(done);
  var label = document.createElement("span");
  label.className = "lbl";
  label.textContent = "Tell the Lead";
  bar.appendChild(label);
  var seen = {};
  var marks = document.querySelectorAll("[data-pick]");
  for (var i = 0; i < marks.length; i++) {
    var v = (marks[i].getAttribute("data-pick") || "").trim();
    if (!v || seen[v]) continue;
    seen[v] = true;
    var b = document.createElement("button");
    b.type = "button";
    b.className = "pick";
    b.textContent = "Pick " + v;
    b.addEventListener("click", (function (v) { return function () { send({ pick: v }); }; })(v));
    bar.appendChild(b);
  }
  var box = document.createElement("input");
  box.type = "text";
  box.placeholder = "Your answer for the Lead about this page";
  box.setAttribute("aria-label", "Your answer for the Lead");
  bar.appendChild(box);
  var go = document.createElement("button");
  go.type = "button";
  go.textContent = "Send";
  bar.appendChild(go);
  var st = document.createElement("span");
  st.className = "st";
  st.setAttribute("role", "status");
  bar.appendChild(st);
  root.appendChild(bar);
  // The space under the page is as high as the bar, so the bar covers none of it.
  var space = document.getElementById("rigroll-bar-space");
  if (space && window.ResizeObserver) new ResizeObserver(function () { space.style.height = bar.offsetHeight + "px"; }).observe(bar);
  // impeccable's toolbar sits at the bottom too: keep it above this bar.
  if (window.ResizeObserver) {
    var lift = document.head.appendChild(document.createElement("style"));
    new ResizeObserver(function () {
      lift.textContent = "#impeccable-live-global-bar{bottom:" + (bar.offsetHeight + 14) + "px!important}";
    }).observe(bar);
  }
  function busy(on) {
    var bs = bar.querySelectorAll("button");
    for (var i = 0; i < bs.length; i++) bs[i].disabled = on;
  }
  function send(what) {
    var body = { page: RR.page };
    if (what.pick) body.pick = what.pick; else body.text = what.text;
    busy(true);
    if (what.pick) done.textContent = "";
    st.textContent = "Sending…";
    fetch(RR.route, {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-RigRoll-Token": RR.token },
      body: JSON.stringify(body)
    }).then(function (r) {
      return r.text().then(function (t) {
        if (r.ok) {
          st.textContent = "Sent to the Lead";
          if (what.pick) done.textContent = "You picked " + what.pick + ". The Lead has it. You can close this tab. You can still change your pick or send a comment.";
          else box.value = "";
        } else {
          done.textContent = "";
          st.textContent = "Not sent: " + (t.trim() || ("the team answered " + r.status));
        }
      });
    }, function () {
      done.textContent = "";
      st.textContent = "This mock has closed. Write to the Lead in the chat, or ask for the page again.";
    }).then(function () { busy(false); });
  }
  function typed() {
    var t = box.value.trim();
    if (!t) { st.textContent = "Type your answer first."; return; }
    send({ text: t });
  }
  go.addEventListener("click", typed);
  box.addEventListener("keydown", function (e) { if (e.key === "Enter") { e.preventDefault(); typed(); } });
})();
</script>
`

// mockSayHTTP takes the bar's message for the Lead, with the checks
// above, and refuses everything else in plain words.
func (f *Factory) mockSayHTTP(w http.ResponseWriter, r *http.Request, dir, port, token string) {
	if r.URL.Path != mockRoute+"say" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "Only sending.", http.StatusMethodNotAllowed)
		return
	}
	if o := r.Header.Get("Origin"); o != "http://127.0.0.1:"+port && o != "http://localhost:"+port {
		http.Error(w, "Only the mock's own page may write to the Lead.", http.StatusForbidden)
		return
	}
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-RigRoll-Token")), []byte(token)) != 1 {
		http.Error(w, "This page is from an older mock; reload it.", http.StatusForbidden)
		return
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		http.Error(w, "The message must be sent as JSON.", http.StatusUnsupportedMediaType)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, mockSayMost))
	if err != nil {
		http.Error(w, "The message is too long; keep it under 8 KB.", http.StatusRequestEntityTooLarge)
		return
	}
	var in struct{ Page, Text, Pick string }
	if err := json.Unmarshal(raw, &in); err != nil {
		http.Error(w, "The message could not be read.", http.StatusBadRequest)
		return
	}
	page, err := mockPage(dir, in.Page)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	msg, err := mockMessage(page, in.Text, in.Pick)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := f.mockSay(msg); err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	f.mockUsed(strings.TrimSpace(in.Pick) != "")
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	io.WriteString(w, "Sent to the Lead.")
}

// mockPage checks the page a message names: an HTML page in the mocks
// folder, given as a plain name.
func mockPage(dir, name string) (string, error) {
	bad := errors.New("The message names no page of the mocks folder.")
	p, err := mockPath(name)
	if err != nil || !isPage(name) || insideMocks(dir, filepath.ToSlash(p)) != nil || !isFile(filepath.Join(dir, p)) {
		return "", bad
	}
	return filepath.ToSlash(p), nil
}

// mockMessage is the owner's message for the Lead about a page.
func mockMessage(page, text, pick string) (string, error) {
	if pick = strings.TrimSpace(pick); pick != "" {
		if len(pick) > 40 || strings.IndexFunc(pick, unicode.IsControl) >= 0 {
			return "", errors.New("That choice's name is not a short plain name.")
		}
		return "Picked " + pick + " on " + page, nil
	}
	if text = strings.TrimSpace(text); text == "" {
		return "", errors.New("There is nothing to send.")
	}
	return "On the mock " + page + ": " + text, nil
}

// mockSay puts the owner's words from a mock page in the Lead's queue, as
// his own message, whether or not the Lead is in a turn.
func (f *Factory) mockSay(msg string) error {
	f.mu.Lock()
	lead := f.member(f.def.Foreman)
	shut := f.shut
	f.mu.Unlock()
	if lead == nil || shut {
		return errors.New("The team is not running, so the Lead cannot get it.")
	}
	select {
	case <-f.closed:
		return errors.New("The team is stopping, so the Lead cannot get it.")
	default:
	}
	f.emit(Event{Kind: "you", Member: lead.Name, Text: msg})
	f.queueLeadNote("", "owner", msg, "", true, nil)
	return nil
}

// liveConfig sets up impeccable's pick-on-page mode for every page of the
// mocks folder: it writes .impeccable/live/config.json with the glob
// **/*.html, or adds the glob to the files a config there lists. A config
// it cannot read is left alone, and it says so.
func liveConfig(dir string) error {
	const glob = "**/*.html"
	rel := ".impeccable/live/config.json"
	if err := insideMocks(dir, rel); err != nil {
		return err
	}
	p := filepath.Join(dir, filepath.FromSlash(rel))
	cfg := map[string]any{}
	raw, err := os.ReadFile(p)
	switch {
	case err == nil:
		if json.Unmarshal(raw, &cfg) != nil {
			return errors.New("the live config could not be read")
		}
		files, ok := cfg["files"].([]any)
		if cfg["files"] != nil && !ok {
			return errors.New("the live config's files is not a list")
		}
		for _, x := range files {
			if x == glob {
				return nil
			}
		}
		cfg["files"] = append(files, glob)
	case os.IsNotExist(err):
		cfg = map[string]any{"files": []any{glob}, "insertBefore": "</body>", "commentSyntax": "html", "cspChecked": true}
	default:
		return err
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(cfg); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, b.Bytes(), 0o644)
}
