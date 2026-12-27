// Package web is rig-roll's server: the one page, its fonts, the JSON
// interface and the event streams, behind the Host and Origin checks and, on
// a server others can reach, the key.
package web

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"rigroll/internal/builder"
	"rigroll/internal/chat"
	"rigroll/internal/factory"
	"rigroll/internal/hub"
	"rigroll/internal/platform"
	"rigroll/internal/sshlink"
	"rigroll/internal/update"
)

//go:embed page.html
var page []byte

// pageVersion names this build's page. /api/app gives it, so a page left
// open across a rebuild sees that it is the older one and reloads.
var pageVersion = func() string { h := sha256.Sum256(page); return hex.EncodeToString(h[:6]) }()

//go:embed fonts
var fonts embed.FS

// csp is the content policy every page is served with.
const csp = "default-src 'self'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'"

// Server answers the page.
type Server struct {
	Hub  *hub.Hub
	Host string // the address the page is reached at, e.g. 127.0.0.1:4600
	// AllowHost is the address the browser uses when it is not Host: in a
	// container the server listens inside and the browser comes through a
	// published port (serve --allow-host). Host stays served, for the
	// members' tools and the command line inside. "" when unused.
	AllowHost string
	// Container says the server runs inside Docker (RIGROLL_DOCKER=1): the
	// page then says what works another way there.
	Container bool
	// Exposed says others can reach this server: it then answers only with
	// the key kept in KeyDir (key.go).
	Exposed bool
	KeyDir  string
	guesses guesses
	Token   string // for the command line
	Stop    func() // called by POST /api/shutdown
	// Builder is the hub's builder agent; its tools call back with
	// BuilderToken.
	Builder      *builder.Builder
	BuilderToken string
	// Update builds rig-roll from its checkout and restarts; nil when the
	// server cannot do that.
	Update Updater
	// Chat is the owner's phone (internal/chat); nil when there is none.
	Chat *chat.Bridge
	// RebuildSettle is how long every team must be idle before a rebuild a
	// Lead asked for starts; RebuildPoll is how often that is looked at.
	// Zero means 5 seconds and 1 second.
	RebuildSettle, RebuildPoll time.Duration
	// SelfPoll is how often auto mode looks whether rig-roll should update
	// itself (selfupdate.go); zero means 10 seconds. Now is the clock of
	// its 30-minute gap; nil means time.Now.
	SelfPoll time.Duration
	Now      func() time.Time
	// RemoteSilence is how long a server's event stream may be quiet before
	// it counts as unreachable, and RemoteRetry how soon it is tried again
	// (remote.go); zero means 45 and 5 seconds.
	RemoteSilence, RemoteRetry time.Duration
	// SSH opens the connections to servers saved with their SSH details; the
	// zero value is the computer's own ssh.
	SSH     sshlink.Client
	remotes remotes
	epoch   string
	mux     *http.ServeMux

	// RestartLimit is how long a restart waits for running work; zero means
	// five minutes (restartwait.go).
	RestartLimit time.Duration

	rmu     sync.Mutex
	pending *pendingRebuild
	// restart is the build started last, while it can wait for the members.
	restart *restartWait
	// following counts the builds whose end is not yet seen to; until
	// then auto mode starts none.
	following int
	// skipHead is the checkout's head whose build failed, or whose
	// self-update was cancelled: auto mode does not try it again.
	skipHead string
}

// Updater is what the server needs of update.Updater.
type Updater interface {
	Rebuild() error
	Status() update.Status
	// State is Status().State without asking git: cheap enough for every
	// message of the hub's stream.
	State() string
}

// Handler returns the server's handler with the security checks in front.
func (s *Server) Handler() http.Handler {
	s.epoch = strconv.FormatInt(time.Now().UnixNano(), 36)
	m := http.NewServeMux()
	m.HandleFunc("GET /{$}", s.page)
	m.HandleFunc("GET /f/{id}", s.page)
	sub, _ := fs.Sub(fonts, "fonts")
	m.Handle("GET /fonts/", http.StripPrefix("/fonts/", http.FileServerFS(sub)))
	m.HandleFunc("GET /favicon.svg", favicon)
	m.HandleFunc("GET /favicon.ico", favicon)
	m.HandleFunc("GET /api/hub", s.overview)
	m.HandleFunc("POST /api/limits", s.limits)
	m.HandleFunc("GET /api/events", s.hubEvents)
	m.HandleFunc("POST /api/factories", s.create)
	m.HandleFunc("POST /api/factories/preview", s.preview)
	m.HandleFunc("POST /api/factories/move", s.moveFactory)
	m.HandleFunc("POST /api/folders", s.folders)
	m.HandleFunc("GET /api/models", s.models)
	m.HandleFunc("GET /api/setup", s.setup)
	m.HandleFunc("POST /api/setup/login", s.linkLogin)
	m.HandleFunc("POST /api/setup/install", s.installPi)
	m.HandleFunc("GET /api/f/{id}", s.onTeam(s.factory))
	m.HandleFunc("GET /api/f/{id}/items/{item}", s.onTeam(s.item))
	m.HandleFunc("GET /api/f/{id}/events", s.onTeam(s.events))
	m.HandleFunc("POST /api/f/{id}/say", s.onTeam(s.say))
	m.HandleFunc("POST /api/f/{id}/pause", s.onTeam(s.pauseTeam)) // pause.go
	m.HandleFunc("POST /api/f/{id}/resume", s.onTeam(s.resumeTeam))
	m.HandleFunc("POST /api/f/{id}/stop", s.onTeam(s.stop))
	m.HandleFunc("POST /api/f/{id}/decisions/{d}", s.onTeam(s.answer))
	m.HandleFunc("POST /api/f/{id}/items/{item}/state", s.onTeam(s.itemState))
	m.HandleFunc("POST /api/f/{id}/items/{item}/continue", s.onTeam(s.itemContinue))
	m.HandleFunc("POST /api/f/{id}/items/{item}/move", s.onTeam(s.itemMove))
	m.HandleFunc("POST /api/f/{id}/items/{item}/edit", s.onTeam(s.itemEdit))
	m.HandleFunc("GET /api/f/{id}/board", s.onTeam(s.board))
	m.HandleFunc("POST /api/f/{id}/items/{item}/lane", s.onTeam(s.itemLane))
	m.HandleFunc("GET /api/f/{id}/members/{m}", s.onTeam(s.member))
	m.HandleFunc("PATCH /api/f/{id}/members/{m}", s.onTeam(s.patchMember))
	m.HandleFunc("PUT /api/f/{id}/members-order", s.onTeam(s.putOrder))
	m.HandleFunc("POST /api/f/{id}/skills/preview", s.onTeam(s.skillLook))
	m.HandleFunc("POST /api/f/{id}/skills", s.onTeam(s.skillAdd))
	m.HandleFunc("DELETE /api/f/{id}/members/{m}/skills/{name}", s.onTeam(s.skillRemove))
	m.HandleFunc("POST /api/f/{id}/members/{m}/skills/{name}/undo", s.onTeam(s.skillUndo))
	m.HandleFunc("POST /api/offered/{extra}/install", s.offeredInstall)
	m.HandleFunc("DELETE /api/offered/{extra}", s.offeredRemove)
	m.HandleFunc("PATCH /api/f/{id}/config", s.onTeam(s.patchConfig))
	m.HandleFunc("GET /api/f/{id}/scale", s.onTeam(s.scale))
	m.HandleFunc("PUT /api/f/{id}/roles/{role}/scale", s.onTeam(s.putScale))
	m.HandleFunc("GET /api/f/{id}/roles/choices", s.onTeam(s.memberChoices))
	m.HandleFunc("POST /api/f/{id}/roles", s.onTeam(s.addMember))
	m.HandleFunc("DELETE /api/f/{id}/roles/{role}", s.onTeam(s.removeSeat))
	m.HandleFunc("POST /api/f/{id}/waiting/{wait}/now", s.onTeam(s.sendNow))
	m.HandleFunc("POST /api/f/{id}/stages", s.onTeam(s.addStage))
	m.HandleFunc("DELETE /api/f/{id}/stages/{stage}", s.onTeam(s.removeStage))
	m.HandleFunc("POST /api/f/{id}/members/{m}/compact", s.onTeam(s.compact))
	m.HandleFunc("POST /api/f/{id}/members/{m}/fresh", s.onTeam(s.fresh))
	m.HandleFunc("POST /api/f/{id}/export", s.onTeam(s.export))
	m.HandleFunc("POST /api/f/{id}/definition/preview", s.definition("preview"))
	m.HandleFunc("POST /api/f/{id}/definition/update", s.definition("update"))
	m.HandleFunc("POST /api/f/{id}/definition/undo", s.definition("undo"))
	m.HandleFunc("DELETE /api/f/{id}", s.remove)
	m.HandleFunc("GET /api/f/{id}/removal", s.removal)
	m.HandleFunc("POST /api/links", s.addLink)
	m.HandleFunc("PATCH /api/links/{link}", s.patchLink)
	m.HandleFunc("DELETE /api/links/{link}", s.removeLink)
	m.HandleFunc("POST /api/far/{id}/{op}", s.farServe)
	m.HandleFunc("POST /api/shutdown", s.shutdown)
	m.HandleFunc("POST /api/save", s.saveTeam)
	m.HandleFunc("POST /api/restore", s.restoreTeam)
	m.HandleFunc("POST /api/release", s.releaseTeam)
	m.HandleFunc("GET /api/app", s.appStatus)
	m.HandleFunc("POST /api/app/rebuild", s.appRebuild)
	m.HandleFunc("POST /api/app/rebuild/cancel", s.appRebuildCancel)
	m.HandleFunc("POST /api/app/rebuild/now", s.appRestartNow)
	m.HandleFunc("POST /api/agent/{tool}", s.agent)
	m.HandleFunc("POST /api/builder/chats", s.builderOpen)
	m.HandleFunc("GET /api/builder/chats/{chat}", s.builderGet)
	m.HandleFunc("POST /api/builder/chats/{chat}/say", s.builderSay)
	m.HandleFunc("POST /api/builder/chats/{chat}/confirm", s.builderConfirm)
	m.HandleFunc("POST /api/builder/tool/{tool}", s.builderTool)
	m.HandleFunc("GET /api/f/{id}/items/{item}/diff", s.onTeam(s.itemDiff))
	m.HandleFunc("GET /api/f/{id}/analytics", s.onTeam(s.analytics))
	m.HandleFunc("GET /api/f/{id}/analytics/seats/{seat}", s.onTeam(s.analyticsSeat))
	m.HandleFunc("GET /api/f/{id}/analytics/conv/{conv}", s.onTeam(s.analyticsConv))
	m.HandleFunc("GET /api/f/{id}/analytics/conv/{conv}/item/{item}", s.onTeam(s.analyticsItem))
	m.HandleFunc("GET /api/f/{id}/analytics/conv/{conv}/find", s.onTeam(s.analyticsFind))
	m.HandleFunc("POST /api/f/{id}/retro", s.onTeam(s.retroNow))
	s.scheduleRoutes(m)
	m.HandleFunc("GET /api/f/{id}/archive", s.onTeam(s.archived))
	m.HandleFunc("GET /api/f/{id}/tidy", s.onTeam(s.tidyPlan))
	m.HandleFunc("POST /api/f/{id}/tidy", s.onTeam(s.tidyNow))
	m.HandleFunc("POST /api/f/{id}/items/{item}/check", s.onTeam(s.recheck))
	m.HandleFunc("POST /api/f/{id}/uploads", s.onTeam(s.upload))
	m.HandleFunc("GET /api/f/{id}/uploads/{name}", s.onTeam(s.uploaded))
	m.HandleFunc("POST /api/f/{id}/reveal", s.onTeam(s.reveal))
	m.HandleFunc("GET /api/f/{id}/send", s.onTeam(s.sendView))
	m.HandleFunc("POST /api/f/{id}/send", s.onTeam(s.sendSet))
	m.HandleFunc("POST /api/f/{id}/send/key", s.onTeam(s.sendKey))
	m.HandleFunc("POST /api/servers", s.addServer)
	m.HandleFunc("GET /api/servers/ssh", s.sshHosts)
	m.HandleFunc("POST /api/servers/test", s.testServer)
	m.HandleFunc("PATCH /api/servers/{server}", s.changeServer)
	m.HandleFunc("DELETE /api/servers/{server}", s.removeServer)
	m.HandleFunc("/api/s/{server}/{path...}", s.relay)
	m.HandleFunc("/api/f/{id}/mock/{part}/{path...}", s.mockFar)
	s.chatRoutes(m)
	s.mux = m
	s.Hub.SetApprover(s.runApproved)
	s.loadServers()
	s.Hub.SetFar(s)
	return http.HandlerFunc(s.guard)
}

// guard refuses a request without the key on a server others can reach, a
// request for another host, and a change that does not come from the page
// itself.
func (s *Server) guard(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if s.Exposed {
		in, done, ok := s.admit(w, r)
		if !ok {
			return
		}
		defer done()
		r = in
	}
	if !s.ownHost(r.Host) {
		reply(w, http.StatusForbidden, map[string]string{"error": "This server only answers at " + s.browserHost() + "."})
		return
	}
	// The command line's calls and members' tools carry their own tokens
	// instead of the page's Origin.
	tokened := commandLine(r.URL.Path) || strings.HasPrefix(r.URL.Path, "/api/agent/") || strings.HasPrefix(r.URL.Path, "/api/builder/tool/")
	if r.Method != http.MethodGet && r.Method != http.MethodHead && !tokened {
		if o := r.Header.Get("Origin"); !strings.HasPrefix(o, "http://") || !s.ownHost(strings.TrimPrefix(o, "http://")) {
			reply(w, http.StatusForbidden, map[string]string{"error": "Only rig-roll's own page can change things here."})
			return
		}
	}
	if s.heldTeam(w, r) {
		return
	}
	s.mux.ServeHTTP(w, r)
}

// ownHost says whether host is an address this server answers at: its
// own, or the allowed one.
func (s *Server) ownHost(host string) bool {
	return host == s.Host || (s.AllowHost != "" && host == s.AllowHost)
}

// browserHost is the address the owner's browser reaches the page at.
func (s *Server) browserHost() string {
	if s.AllowHost != "" {
		return s.AllowHost
	}
	return s.Host
}

func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", csp)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(page)
}

// icon is the mark of the page (logo in page.html): a ring and, off its
// centre, the one who steers. It has a ground of its own, so that it shows on
// a light tab bar too. A browser keeps a tab's icon for days, so the page asks
// for it by the sum of the drawing: a new drawing has a new address.
const icon = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><rect width="24" height="24" rx="5.5" fill="#111014"/><circle cx="12" cy="12" r="9.2" fill="none" stroke="#ECEAF0" stroke-width="1.8"/><circle cx="14.8" cy="12" r="4.3" fill="#B69CFF"/></svg>`

func favicon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write([]byte(icon))
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, err error) {
	reply(w, code, map[string]string{"error": err.Error()})
}

// maxBody is the largest body a call may send; errUnread refuses one that
// cannot be read.
const maxBody = 4 << 20

var errUnread = errors.New("The request could not be read.")

func read(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(v); err != nil {
		fail(w, http.StatusBadRequest, errUnread)
		return false
	}
	return true
}

func (s *Server) fac(w http.ResponseWriter, r *http.Request) *factory.Factory {
	f := s.Hub.Factory(r.PathValue("id"))
	if f == nil {
		fail(w, http.StatusNotFound, fmt.Errorf("There is no running team %q.", r.PathValue("id")))
	}
	return f
}

// onTeam hands a request's team to h; fac has answered for an unknown one.
func (s *Server) onTeam(h func(http.ResponseWriter, *http.Request, *factory.Factory)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if f := s.fac(w, r); f != nil {
			h(w, r, f)
		}
	}
}

// answer gives err with the status code, or v.
func answer(w http.ResponseWriter, code int, v any, err error) {
	if err != nil {
		fail(w, code, err)
		return
	}
	reply(w, 200, v)
}

func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	reply(w, 200, struct {
		hub.Overview
		Servers []serverView `json:"servers,omitempty"`
	}{s.Hub.Overview(), s.serverViews()})
}

// limits asks the providers for what is old of the plan limits, for the
// panel the page just opened, and answers with them.
func (s *Server) limits(w http.ResponseWriter, _ *http.Request) {
	// Not the request's context: a closed page does not make the question fail.
	s.Hub.Plan().Refresh(context.Background())
	reply(w, 200, s.Hub.Plan().View())
}

func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	var in hub.CreateRequest
	if !read(w, r, &in) {
		return
	}
	out, err := s.Hub.Create(in)
	if err != nil {
		if out != nil {
			reply(w, http.StatusConflict, map[string]any{"error": err.Error(), "id": out.ID})
			return
		}
		// Only hooks can be left out on the owner's word, so only then does
		// the answer carry them; the page offers the import without them.
		if stop, ok := errors.AsType[*hub.HooksError](err); ok {
			reply(w, http.StatusBadRequest, map[string]any{"error": err.Error(), "hooks": stop.Hooks})
			return
		}
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, 200, out)
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	reply(w, 200, s.Hub.CheckSetup())
}

func (s *Server) linkLogin(w http.ResponseWriter, r *http.Request) {
	err := s.Hub.LinkLogin()
	answer(w, http.StatusConflict, s.Hub.CheckSetup(), err)
}

func (s *Server) installPi(w http.ResponseWriter, r *http.Request) {
	err := s.Hub.InstallPi()
	answer(w, http.StatusConflict, s.Hub.CheckSetup(), err)
}

func (s *Server) models(w http.ResponseWriter, r *http.Request) {
	m, err := s.Hub.Models(r.URL.Query().Get("refresh") != "")
	if err != nil {
		fail(w, http.StatusBadGateway, fmt.Errorf("Pi could not list its models: %w", err))
		return
	}
	reply(w, 200, map[string]any{"models": m, "latest": factory.LatestChoices(s.Hub.ModelList())})
}

// factoryView is GET /api/f/{id}.
type factoryView struct {
	factory.Summary
	Items       []*factory.ItemSummary `json:"items"`
	StateDir    string                 `json:"stateDir"`
	StageList   []StageView            `json:"stageList"`
	RevealLabel string                 `json:"revealLabel"`
	Address     string                 `json:"address"`
	// LeadAsk is what the Lead asks the owner for first, with whether the
	// owner lets it do that without asking (Settings).
	LeadAsk []actionInfo `json:"leadAsk"`
}

// StageView is one stage of the team's blueprint, for How work runs.
type StageView struct {
	Name   string `json:"name"`
	Worker string `json:"worker"`
	Gates  string `json:"gates"`
}

func (s *Server) factory(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	v := factoryView{Summary: f.Summary(), Items: f.Items(), StateDir: f.Dir(),
		RevealLabel: platform.RevealLabel(), Address: s.browserHost() + "/f/" + f.ID, LeadAsk: askList(f), StageList: []StageView{}}
	if v.Items == nil {
		v.Items = []*factory.ItemSummary{}
	}
	if def := f.Def(); def.Blueprint != nil {
		for _, st := range def.Blueprint.Root.Stages {
			var g []string
			for _, x := range st.Gates {
				g = append(g, x.Name)
			}
			v.StageList = append(v.StageList, StageView{Name: st.Name, Worker: st.Worker, Gates: strings.Join(g, ", ")})
		}
	}
	reply(w, 200, v)
}

func (s *Server) item(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	it, ok := f.Item(r.PathValue("item"))
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("There is no item %s.", r.PathValue("item")))
		return
	}
	n, ended := f.EndOf(it.ID)
	if !ended {
		reply(w, 200, it)
		return
	}
	// An ended task also says its end in the phone's words, for the news.
	said, need := chat.EndWords(n.Sentence, n.Report, n.Need)
	type end struct {
		Sentence string `json:"sentence"`
		Need     string `json:"need,omitempty"`
	}
	reply(w, 200, struct {
		*factory.Item
		End end `json:"end"`
	}{it, end{said, need}})
}

func (s *Server) say(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	var in struct {
		Member, Text, About string
		Files               []string
		Marks               []int // [image-N] per file, 0 for none; nil from an older page
		New                 bool
		Later               bool   // a new task goes to the Backlog, not in line
		Only                bool   // words about a task that move nothing
		Zone                string // the browser's time zone, for schedules
	}
	if !read(w, r, &in) {
		return
	}
	f.SeenZone(in.Zone)
	var id string
	var err error
	if in.Later && in.New && in.About == "" && in.Member == f.Lead() {
		id, err = f.SayForLater(in.Text, in.Files, in.Marks)
	} else if in.Only {
		err = f.SayOnly(in.Member, in.Text, in.About, in.Files, in.Marks)
	} else {
		id, err = f.SayWithMarks(in.Member, in.Text, in.About, in.Files, in.Marks, in.New)
	}
	answer(w, http.StatusConflict, map[string]string{"item": id}, err)
}

func (s *Server) stop(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	var in struct{ Member string }
	if !read(w, r, &in) {
		return
	}
	answer(w, http.StatusConflict, map[string]string{}, f.Stop(in.Member))
}

func (s *Server) answer(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	var in struct {
		Answer, Text string
		Confirm      bool
		// A plan card's numbers; left out, the card's own.
		Workers *int
		Cap     *float64
	}
	if !read(w, r, &in) {
		return
	}
	err := f.AnswerWith(r.PathValue("d"), in.Answer, in.Text, in.Confirm, factory.PlanAnswer{Workers: in.Workers, Cap: in.Cap})
	answer(w, http.StatusConflict, map[string]string{}, err)
}

func (s *Server) itemState(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	var in struct{ State string }
	if !read(w, r, &in) {
		return
	}
	answer(w, http.StatusConflict, map[string]string{}, f.SetItemState(r.PathValue("item"), in.State))
}

// itemContinue is the owner's Continue on a task that stopped.
func (s *Server) itemContinue(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	answer(w, http.StatusConflict, map[string]string{}, f.Continue(r.PathValue("item")))
}

// itemMove is the owner's Run next, Move up and Move down on a task that
// waits in line.
func (s *Server) itemMove(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	var in struct{ Where, Ref string }
	if !read(w, r, &in) {
		return
	}
	out, err := f.MoveTaskByOwner(r.PathValue("item"), in.Where, in.Ref)
	answer(w, http.StatusConflict, map[string]string{"result": out}, err)
}

// board is every task in its lane, for the page's Board view.
func (s *Server) board(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	reply(w, 200, f.Board())
}

// itemLane is the owner's move by hand on the board: the task goes to
// another lane through the same door as the Lead's task_move with a lane.
// A move that would stop a copy's stage comes back with stops set, so the
// page asks the owner and sends it again with sure.
func (s *Server) itemLane(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	var in struct {
		Lane, Seen, Need string
		Sure             bool
	}
	if !read(w, r, &in) {
		return
	}
	out, err := f.MoveLaneByOwner(r.PathValue("item"), in.Lane, factory.HandMove{Seen: in.Seen, Need: in.Need, Sure: in.Sure})
	if stops, ok := errors.AsType[*factory.ErrMoveStops](err); ok {
		reply(w, http.StatusConflict, map[string]any{"error": err.Error(), "stops": true, "question": stops.Ask})
		return
	}
	answer(w, http.StatusConflict, map[string]string{"result": out}, err)
}

// itemEdit is the owner's Edit on a task that waits in line or in Blocked
// and has not started: a new title, a new text for the whole request and
// the tasks it needs.
func (s *Server) itemEdit(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	var in struct {
		Title, Text string
		Needs       *[]string
		NoMerge     *bool
	}
	if !read(w, r, &in) {
		return
	}
	out, err := f.EditTaskByOwnerWith(r.PathValue("item"), factory.TaskEdit{Title: in.Title, Text: in.Text, Needs: in.Needs, NoMerge: in.NoMerge})
	answer(w, http.StatusConflict, map[string]string{"result": out}, err)
}

func (s *Server) member(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	name := r.PathValue("m")
	sec, path, err := f.PromptSections(name)
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	out := map[string]any{"sections": sec, "promptPath": path}
	reply(w, 200, out)
}

func (s *Server) patchMember(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	var in factory.MemberPatch
	if !read(w, r, &in) {
		return
	}
	answer(w, http.StatusBadRequest, map[string]string{}, f.PatchMember(r.PathValue("m"), in))
}

func (s *Server) putOrder(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	var in struct {
		Order []string `json:"order"`
	}
	if !read(w, r, &in) {
		return
	}
	answer(w, http.StatusBadRequest, map[string]string{}, f.SetOrder(in.Order))
}

func (s *Server) patchConfig(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	var in factory.ConfigPatch
	if !read(w, r, &in) {
		return
	}
	answer(w, http.StatusBadRequest, map[string]string{}, s.patchTeam(f, in))
}

// scale is the Scaling list, with the roles, pins and holds.
func (s *Server) scale(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	reply(w, 200, f.Scale())
}

// sendNow gives a message that waits for a free copy to the copy named in
// the body ({copy}) at once: "Send to Builder-1 now".
func (s *Server) sendNow(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	var in struct{ Copy string }
	if !read(w, r, &in) {
		return
	}
	answer(w, http.StatusBadRequest, map[string]string{}, f.SendNow(r.PathValue("wait"), in.Copy))
}

// removeSeat is the owner's Remove this seat. A seat the team needs is
// refused in plain words.
func (s *Server) removeSeat(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	out, err := f.RemoveMember(r.PathValue("role"))
	answer(w, http.StatusConflict, map[string]string{"result": out}, err)
}

// memberChoices lists the ready-made members and where one can step in.
func (s *Server) memberChoices(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	reply(w, 200, f.MemberChoices())
}

// addMember adds a member with a stage of its own.
func (s *Server) addMember(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	var in factory.NewMember
	if !read(w, r, &in) {
		return
	}
	id, err := f.AddMember(in)
	if err == nil {
		f.LeadDid("You added " + f.MemberName(id) + " to the team.")
	}
	answer(w, http.StatusConflict, map[string]string{"id": id}, err)
}

// putScale sets how many copies a role runs. Three shapes: {pin: n} or
// {pin: null} (a fixed number, or back to rig-roll decides; anyway to go
// past its highest), {lowest, highest} (its range), or all three together,
// which is the page's whole scale control saved in one call.
func (s *Server) putScale(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	var in struct {
		Pin             json.RawMessage
		Anyway          bool
		Why             string
		Lowest, Highest *int
	}
	if !read(w, r, &in) {
		return
	}
	role := r.PathValue("role")
	var n *int
	if len(in.Pin) > 0 && string(in.Pin) != "null" {
		var v int
		if err := json.Unmarshal(in.Pin, &v); err != nil {
			fail(w, http.StatusBadRequest, errors.New("A fixed number is a whole number of copies, or null for rig-roll decides."))
			return
		}
		n = &v
	}
	sized := func(out string, err error) {
		if past, ok := errors.AsType[*factory.PastHighest](err); ok {
			// The page asks this and sends the same again with anyway.
			reply(w, http.StatusBadRequest, map[string]string{"error": err.Error(), "confirm": past.Ask})
			return
		}
		answer(w, http.StatusBadRequest, map[string]string{"result": out}, err)
	}
	switch {
	case (in.Lowest != nil || in.Highest != nil) && (in.Lowest == nil || in.Highest == nil):
		fail(w, http.StatusBadRequest, errors.New("Give both lowest and highest."))
	case in.Lowest != nil && len(in.Pin) > 0:
		sized(f.SetSize(role, *in.Lowest, *in.Highest, n, in.Anyway))
	case in.Lowest != nil:
		answer(w, http.StatusBadRequest, map[string]string{}, f.SetBounds(role, *in.Lowest, *in.Highest))
	case len(in.Pin) > 0:
		sized(f.SetPin(role, n, "owner", in.Why, in.Anyway))
	default:
		fail(w, http.StatusBadRequest, errors.New("Send a fixed number (or null), or lowest and highest."))
	}
}

func (s *Server) compact(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	answer(w, http.StatusConflict, map[string]string{}, f.Compact(r.PathValue("m"), ""))
}

func (s *Server) fresh(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	answer(w, http.StatusConflict, map[string]string{}, f.FreshStart(r.PathValue("m")))
}

func (s *Server) export(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	var in struct{ Dir string }
	if !read(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Dir) == "" {
		fail(w, http.StatusBadRequest, errors.New("Name the folder to export to."))
		return
	}
	answer(w, http.StatusBadRequest, map[string]string{}, exportTo(f, in.Dir))
}

// definition is the owner's "Update the team's definition" on Factory
// config: preview, update or undo. The answer is {text, current}: current says
// a preview found nothing to update.
func (s *Server) definition(what string) http.HandlerFunc {
	return s.onTeam(func(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
		var in struct {
			Dir     string
			Prompts bool
		}
		if !read(w, r, &in) {
			return
		}
		text, current, err := definitionDo(f, what, in.Dir, in.Prompts)
		answer(w, http.StatusBadRequest, map[string]any{"text": text, "current": current}, err)
	})
}

func definitionDo(f *factory.Factory, what, dir string, prompts bool) (text string, current bool, err error) {
	switch what {
	case "preview":
		return f.DefinitionPreview(dir, prompts)
	case "update":
		text, err = f.DefinitionUpdate(dir, prompts)
	default:
		text, err = f.DefinitionUndo()
	}
	return text, false, err
}

// removal says what removing the factory would stop and take along, for the
// confirm window. It changes nothing.
func (s *Server) removal(w http.ResponseWriter, r *http.Request) {
	p, err := s.Hub.RemovalPreview(r.PathValue("id"))
	answer(w, http.StatusNotFound, p, err)
}

// remove forgets a factory; with ?files=delete the team's own folder is
// deleted too, and the answer says so. An error with removed set means the
// factory is gone, but not all that was to go with it.
func (s *Server) remove(w http.ResponseWriter, r *http.Request) {
	id, files := r.PathValue("id"), false
	do := s.Hub.Remove
	switch r.URL.Query().Get("files") {
	case "", "keep":
	case "delete":
		files, do = true, s.Hub.RemoveWithFiles
	default:
		fail(w, http.StatusBadRequest, errors.New("files is keep or delete."))
		return
	}
	err := do(id)
	var left *hub.LeftError
	var refused *hub.RefusedError
	var none *hub.NoFactoryError
	switch {
	case err == nil:
		reply(w, 200, map[string]bool{"deleted": files})
	case errors.As(err, &left):
		reply(w, http.StatusInternalServerError, map[string]any{"error": err.Error(), "removed": true})
	case errors.As(err, &none):
		fail(w, http.StatusNotFound, err)
	case errors.As(err, &refused):
		fail(w, http.StatusConflict, err)
	default:
		fail(w, http.StatusInternalServerError, err)
	}
}

func (s *Server) shutdown(w http.ResponseWriter, r *http.Request) {
	if !s.ownCommand(w, r, "stop the server") {
		return
	}
	reply(w, 200, map[string]string{})
	if s.Stop != nil {
		go s.Stop()
	}
}

// --- event streams ---

// An event stream with nothing to say sends stillHere every heartbeat, well
// within the silence a far server is given (RemoteSilence).
const (
	heartbeat = 20 * time.Second
	stillHere = ": still here\n\n"
)

// sse starts an event stream. net/http's writers can all flush.
func sse(w http.ResponseWriter) http.Flusher {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	return w.(http.Flusher)
}

func (s *Server) hubEvents(w http.ResponseWriter, r *http.Request) {
	fl := sse(w)
	wake, done := s.Hub.Subscribe()
	defer done()
	far, farDone := s.watchServers()
	defer farDone()
	tell := func() { fmt.Fprintf(w, "data: {\"app\":%q}\n\n", s.appMark()) }
	tell()
	fl.Flush()
	for {
		select {
		case <-wake:
			// Changes come in bursts; one message for each burst is enough.
			time.Sleep(150 * time.Millisecond)
			select {
			case <-wake:
			default:
			}
			tell()
		case <-far:
			tell()
		case <-time.After(heartbeat):
			fmt.Fprint(w, stillHere)
		case <-r.Context().Done():
			return
		}
		fl.Flush()
	}
}

// appMark is where a rebuild stands, for the hub's stream: pending while
// a Lead's hub_rebuild waits, else the updater's state (idle, building,
// failed, restarting). The page asks /api/app again when it changes, so
// the top bar follows a rebuild the page did not start.
func (s *Server) appMark() string {
	if s.pendingRebuild() != nil {
		return "pending"
	}
	if s.Update == nil {
		return "idle"
	}
	return s.Update.State()
}

// events streams one factory's events. An event's id is "<epoch>-<seq>";
// a page that reconnects to a restarted server gets a reset first and then
// everything again.
func (s *Server) events(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	var after int64
	reset := false
	if last := r.Header.Get("Last-Event-ID"); last != "" {
		ep, seq, _ := strings.Cut(last, "-")
		if ep == s.epoch {
			after, _ = strconv.ParseInt(seq, 10, 64)
		} else {
			reset = true
		}
	}
	fl := sse(w)
	wake, done := f.Subscribe()
	defer done()
	if reset {
		fmt.Fprint(w, "data: {\"kind\":\"reset\"}\n\n")
	}
	for {
		for _, e := range f.Since(after) {
			b, _ := json.Marshal(e)
			fmt.Fprintf(w, "id: %s-%d\ndata: %s\n\n", s.epoch, e.Seq, b)
			after = e.Seq
		}
		fl.Flush()
		select {
		case <-wake:
		case <-time.After(heartbeat):
			fmt.Fprint(w, stillHere)
		case <-r.Context().Done():
			return
		}
	}
}

func linkFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, hub.ErrNoLink):
		fail(w, http.StatusNotFound, err)
	case errors.Is(err, hub.ErrLinkExists):
		fail(w, http.StatusConflict, err)
	default:
		fail(w, http.StatusBadRequest, err)
	}
}

func (s *Server) addLink(w http.ResponseWriter, r *http.Request) {
	var in struct {
		From, To, Prompt string
		Ask              *bool
		Into             string // waiting (or empty) or backlog
		When             string // done (or empty) or hand
	}
	if !read(w, r, &in) {
		return
	}
	ask := in.Ask == nil || *in.Ask
	l, err := s.Hub.AddLinkWhen(in.From, in.To, in.Prompt, ask, in.Into, in.When)
	if err != nil {
		linkFail(w, err)
		return
	}
	reply(w, 200, l)
}

func (s *Server) patchLink(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Ask    *bool
		Prompt *string
		Into   *string
	}
	if !read(w, r, &in) {
		return
	}
	if in.Ask == nil && in.Prompt == nil && in.Into == nil {
		fail(w, http.StatusBadRequest, errors.New("Say whether to ask first, give the link's new prompt, or say which lane the work goes into."))
		return
	}
	id := r.PathValue("link")
	if in.Into != nil {
		if err := s.Hub.SetLinkInto(id, *in.Into); err != nil {
			linkFail(w, err)
			return
		}
	}
	if in.Prompt != nil {
		if err := s.Hub.SetLinkPrompt(id, *in.Prompt); err != nil {
			linkFail(w, err)
			return
		}
	}
	if in.Ask != nil {
		if err := s.Hub.SetLinkAsk(id, *in.Ask); err != nil {
			linkFail(w, err)
			return
		}
	}
	reply(w, 200, map[string]string{})
}

func (s *Server) removeLink(w http.ResponseWriter, r *http.Request) {
	if err := s.Hub.RemoveLink(r.PathValue("link")); err != nil {
		linkFail(w, err)
		return
	}
	reply(w, 200, map[string]string{})
}

// appStatus is GET /api/app: the build, and a rebuild a Lead asked for.
type appStatus struct {
	update.Status
	// Note is the line about the last rebuild a Lead asked for.
	Note string `json:"note,omitempty"`
	// Pending is set while a Lead's rebuild waits for every team to be
	// idle; PendingBy says whose, and WaitingOn who is still working, also
	// while a built restart waits (State is waiting).
	Pending   bool     `json:"pending,omitempty"`
	PendingBy string   `json:"pendingBy,omitempty"`
	WaitingOn []string `json:"waitingOn,omitempty"`
	// WaitingStages is how many stages the rebuild still waits for; no new
	// one starts meanwhile. Waits says it in words for the top bar.
	WaitingStages int    `json:"waitingStages"`
	Waits         string `json:"waits,omitempty"`
	// Working is how many members are at work in every team here: what a
	// restart stops.
	Working int `json:"working"`
	// Page names the page this server serves (pageVersion).
	Page string `json:"page"`
	// Container says the server runs in its Docker image.
	Container bool `json:"container,omitempty"`
}

func (s *Server) app() appStatus {
	var a appStatus
	if s.Update == nil {
		a.Status = update.Status{State: "idle", Newer: -1, Error: "This server cannot build itself."}
	} else {
		a.Status = s.Update.Status()
	}
	a.Page = pageVersion
	a.Container = s.Container
	a.Note = s.Hub.RebuildNote()
	a.Working = s.Hub.WorkingMembers()
	if p := s.pendingRebuild(); p != nil {
		a.Pending, a.PendingBy, a.WaitingOn = true, p.by, s.Hub.Busy()
		a.WaitingStages = s.Hub.DrainStages()
	}
	if a.State == "waiting" {
		s.waitingStatus(&a)
	}
	return a
}

// appStatus says which build is running and whether the checkout is newer.
func (s *Server) appStatus(w http.ResponseWriter, r *http.Request) {
	reply(w, 200, s.app())
}

// appRebuild builds rig-roll from its checkout and, when that works,
// restarts on the new build once running commands have ended. A rebuild a
// Lead set for later is done by this one, and that Lead is told after the
// restart.
func (s *Server) appRebuild(w http.ResponseWriter, r *http.Request) {
	if s.Update == nil {
		fail(w, http.StatusNotImplemented, errors.New("This server cannot build itself."))
		return
	}
	p := s.takePending()
	wait := newRestartWait(false, "")
	if p != nil {
		// The page's rebuild starts now and takes the Lead's place; if it
		// does not happen, the line goes on.
		s.Hub.SetDrain(false)
		s.saveNote(p)
		wait.factory = p.factory
	}
	if err := s.build(wait); err != nil {
		if p != nil {
			s.Hub.DropRebuildNote()
		}
		fail(w, http.StatusConflict, err)
		return
	}
	if p == nil {
		p = &pendingRebuild{} // nobody to tell
	}
	go s.follow(p)
	reply(w, 200, s.app())
}

// appRebuildCancel is the page's Cancel, on a rebuild set for later or on
// a restart that waits.
func (s *Server) appRebuildCancel(w http.ResponseWriter, r *http.Request) {
	var fid string
	if p := s.takePending(); p != nil {
		fid = p.factory
		s.Hub.SetDrain(false)
	} else if wait := s.cancelBuild(); wait != nil {
		if !wait.auto {
			fid = wait.factory
		}
	} else {
		fail(w, http.StatusConflict, errors.New("No rebuild is set for later."))
		return
	}
	if f := s.Hub.Factory(fid); f != nil {
		f.TellLead("The owner cancelled the rebuild of rig-roll you set for later. The line goes on.")
	}
	reply(w, 200, s.app())
}
