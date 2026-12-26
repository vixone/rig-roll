package hub

// Links between a team here and a team on a connected server (design 8.3).
// The link is kept here alone, and this rig-roll does all the calling: it
// reads the sending team's feed of finished work, gives each piece to the
// other team once, by its key, and tells the sender what became of it. A
// server knows nothing of the link, so nothing it says can make one.
//
// <home>/farlinks.json holds where each feed has been read to and what waits
// to go out, one file each in <home>/far.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"rigroll/internal/factory"
	"rigroll/internal/store"
)

// FarCaller reaches the connected servers (internal/web).
type FarCaller interface {
	// ServerName is the name of a connected server, or "".
	ServerName(server string) string
	// Call posts body to a server. It fails while the server cannot be
	// reached.
	Call(ctx context.Context, server, path string, body []byte) (status int, resp []byte, err error)
}

// FarRequest is what one rig-roll asks of a team of another: POST
// /api/far/{team}/next, /work or /note.
type FarRequest struct {
	// next: the reader, the last entry it has, and whether it starts or
	// stops reading.
	Sub   string `json:"sub,omitempty"`
	After int    `json:"after,omitempty"`
	Join  bool   `json:"join,omitempty"`
	Leave bool   `json:"leave,omitempty"`
	// work: a task to open. note: a line for the task Task.
	Key   string               `json:"key,omitempty"`
	From  factory.Origin       `json:"from,omitzero"`
	Title string               `json:"title,omitempty"`
	Text  string               `json:"text,omitempty"`
	Into  string               `json:"into,omitempty"`
	Files []factory.PassedFile `json:"files,omitempty"`
	Left  []factory.LeftFile   `json:"left,omitempty"`
	Task  string               `json:"task,omitempty"`
	Note  string               `json:"note,omitempty"`
}

// FarAnswer is what it answers.
type FarAnswer struct {
	Hub   string          `json:"hub,omitempty"`
	Name  string          `json:"name,omitempty"`
	Feed  string          `json:"feed,omitempty"`
	Head  int             `json:"head,omitempty"`
	Entry *factory.Passed `json:"entry,omitempty"`
	Task  string          `json:"task,omitempty"`
	// Refused is why the work is not taken, for good.
	Refused string `json:"refused,omitempty"`
}

// farOld says a rig-roll is too old to pass work.
const farOld = "%s runs an older rig-roll that cannot pass work. Update rig-roll on %s."

type farEnd struct {
	Feed   string `json:"feed"`
	Hub    string `json:"hub"`
	Name   string `json:"name"` // the team's
	Cursor int    `json:"cursor"`
}

type farSent struct {
	Ref  string `json:"ref"` // the sending team
	Task string `json:"task"`
	Link string `json:"link"`
}

type farState struct {
	Hub   string             `json:"hub"`   // this rig-roll, in chains
	Ends  map[string]*farEnd `json:"ends"`  // by team, here or server~team
	Since map[string]int     `json:"since"` // the feed's head when a link was made
	Feeds map[string]string  `json:"feeds"` // by link, the server team's feed id then
	Queue []string           `json:"queue"` // items to go out, in order
	Sent  map[string]farSent `json:"sent"`  // by "team/task" it was opened as
}

// farItem is one thing waiting to go out, or for the owner's Yes.
type farItem struct {
	Link   string     `json:"link"`
	From   string     `json:"from"` // the sending team
	Task   string     `json:"task"` // and its task
	To     string     `json:"to"`
	ToName string     `json:"toName"`
	Op     string     `json:"op"` // work | note
	Req    FarRequest `json:"req"`
	// Feed is the link's server team, by its feed id: nothing is sent to another.
	Feed string `json:"feed,omitempty"`
}

type far struct {
	mu      sync.Mutex // guards st and the files; never held over a call
	round   sync.Mutex // one round at a time
	join    sync.Mutex // a leave never crosses a new link's join
	st      farState
	trouble map[string]string // by link, guarded by Hub.mu
	caller  FarCaller         // set once, by SetFar
	kick    chan struct{}
	done    sync.WaitGroup
}

func isFar(ref string) bool { return strings.Contains(ref, "~") }

func (h *Hub) loadFar() error {
	h.far.kick = make(chan struct{}, 1)
	path := filepath.Join(h.opt.Home, "farlinks.json")
	if _, err := store.ReadJSON(path, &h.far.st); err != nil {
		return fmt.Errorf("%s is damaged: %w", path, err)
	}
	st := &h.far.st
	if st.Ends == nil {
		st.Ends = map[string]*farEnd{}
	}
	if st.Since == nil {
		st.Since = map[string]int{}
	}
	if st.Feeds == nil {
		st.Feeds = map[string]string{}
	}
	if st.Sent == nil {
		st.Sent = map[string]farSent{}
	}
	if st.Hub == "" {
		st.Hub = randomHex(8) // written with the first link
	}
	return nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// saveFar writes the state. Call with far.mu held.
func (h *Hub) saveFar() error {
	return store.WriteJSON(filepath.Join(h.opt.Home, "farlinks.json"), h.far.st)
}

// SetFar lets links reach servers and starts passing their work on. It goes
// on until the hub closes.
func (h *Hub) SetFar(c FarCaller) {
	h.far.caller = c
	h.far.done.Add(1)
	go func() {
		defer h.far.done.Done()
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for {
			h.farRound()
			select {
			case <-h.far.kick:
			case <-t.C:
			case <-h.ctx.Done():
				return
			}
		}
	}()
}

// FarKick has waiting work tried now: something happened that may move it.
func (h *Hub) FarKick() {
	select {
	case h.far.kick <- struct{}{}:
	default:
	}
}

// FarServe does one thing another rig-roll, or this one, asks of a team here.
func (h *Hub) FarServe(team, op string, req FarRequest) (FarAnswer, int, error) {
	f, why := h.running(team)
	switch op {
	case "next":
		if f == nil {
			return FarAnswer{}, http.StatusNotFound, errors.New("There is no team " + team + " here.")
		}
		feed, head, e, err := f.FeedNext(req.Sub, req.After, req.Join, req.Leave)
		if err != nil {
			return FarAnswer{}, http.StatusInternalServerError, err
		}
		h.far.mu.Lock()
		me := h.far.st.Hub
		if req.Join {
			err = h.saveFar() // the id is in chains from now on
		}
		h.far.mu.Unlock()
		if err != nil {
			return FarAnswer{}, http.StatusInternalServerError, err
		}
		return FarAnswer{Hub: me, Name: h.nameOf(team, team), Feed: feed, Head: head, Entry: e}, http.StatusOK, nil
	case "work":
		name := h.nameOf(team, team)
		if f == nil {
			msg := "Could not send this to " + name + ": that factory is missing or could not start."
			if why != "" {
				msg += " " + why
			}
			return FarAnswer{Refused: msg}, http.StatusOK, nil
		}
		if f.Held() {
			return FarAnswer{Refused: "Not sent to " + name + ". " + factory.HeldSaid(team)}, http.StatusOK, nil
		}
		if contains(req.From.Chain, team) {
			return FarAnswer{Refused: "Not sent to " + name + ": the work came from there."}, http.StatusOK, nil
		}
		req.From.Project = ""
		id, err := f.OpenPassed(req.Key, req.Text, req.Title, req.From, req.Into, req.Files, req.Left)
		if errors.Is(err, factory.ErrStopping) {
			return FarAnswer{}, http.StatusServiceUnavailable, err
		}
		if err != nil {
			return FarAnswer{Refused: "Could not send this to " + name + ": " + err.Error()}, http.StatusOK, nil
		}
		h.notify()
		return FarAnswer{Task: id}, http.StatusOK, nil
	case "note":
		if f != nil {
			f.NotePassed(req.Key, req.Task, req.Note)
			h.notify()
		}
		return FarAnswer{}, http.StatusOK, nil
	}
	return FarAnswer{}, http.StatusNotFound, errors.New("rig-roll does not know this call.")
}

// running is the open team, started once more when it is registered and not
// running; why says what stopped it.
func (h *Hub) running(id string) (*factory.Factory, string) {
	h.dmu.Lock()
	defer h.dmu.Unlock()
	if f := h.Factory(id); f != nil {
		return f, ""
	}
	for _, e := range h.Entries() {
		if e.ID == id {
			f, err := h.open(e)
			if err != nil {
				return nil, firstLine(err.Error())
			}
			return f, ""
		}
	}
	return nil, ""
}

// farOp is FarServe for a team here or on a server. An error means: not now.
func (h *Hub) farOp(ctx context.Context, ref, op string, req FarRequest) (FarAnswer, error) {
	server, team, far := strings.Cut(ref, "~")
	if !far {
		a, _, err := h.FarServe(ref, op, req)
		return a, err
	}
	var a FarAnswer
	if h.far.caller == nil || h.far.caller.ServerName(server) == "" {
		return a, errNotConnected
	}
	name := h.far.caller.ServerName(server)
	body, err := json.Marshal(req)
	if err != nil {
		return a, err
	}
	status, resp, err := h.far.caller.Call(ctx, server, "/api/far/"+team+"/"+op, body)
	if err != nil {
		return a, &farAway{name}
	}
	var said struct{ Error string }
	isJSON := json.Unmarshal(resp, &said) == nil
	switch {
	case status == http.StatusOK && isJSON && json.Unmarshal(resp, &a) == nil:
		a.Refused = clipOne(a.Refused, 300)
		return a, nil
	case (status == http.StatusNotFound || status == http.StatusMethodNotAllowed) && !isJSON:
		return a, fmt.Errorf(farOld, name, name)
	case isJSON && said.Error != "" && status < 500:
		return a, errors.New(name + " says: " + clipOne(said.Error, 300))
	}
	return a, &farAway{name}
}

var errNotConnected = errors.New("That server is not connected.")

// farAway is a server that cannot be reached now: its card says so already.
type farAway struct{ name string }

func (e *farAway) Error() string {
	return e.name + " cannot be reached."
}

func clipOne(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		s = string(r[:n-1]) + "…"
	}
	return s
}

// rebase moves a chain from one rig-roll's names to another's: a team of the
// one that holds the chain has a plain id, any other is hub:team.
func rebase(chain []string, from, to string) []string {
	out := make([]string, len(chain))
	for i, e := range chain {
		if !strings.Contains(e, ":") {
			e = from + ":" + e
		}
		out[i] = strings.TrimPrefix(e, to+":")
	}
	return out
}

// endName is a team's name in the owner's words.
func (h *Hub) endName(ref string) string {
	server, team, far := strings.Cut(ref, "~")
	if !far {
		return h.nameOf(ref, ref)
	}
	h.far.mu.Lock()
	if e := h.far.st.Ends[ref]; e != nil && e.Name != "" {
		team = e.Name
	}
	h.far.mu.Unlock()
	if h.far.caller != nil && h.far.caller.ServerName(server) != "" {
		server = h.far.caller.ServerName(server)
	}
	return team + " on " + server
}

// farLinks are the links that reach a server.
func (h *Hub) farLinks() []Link {
	var out []Link
	for _, l := range h.Links() {
		if isFar(l.From) || isFar(l.To) {
			out = append(out, l)
		}
	}
	return out
}

func (h *Hub) link(id string) (Link, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if i := h.linkIndexLocked(id); i >= 0 {
		return h.links[i], true
	}
	return Link{}, false
}

var hubID = regexp.MustCompile(`^[0-9a-f]{16}$`)

// addFarLink makes a link with a server's team at one end. Both ends are
// read from now on: the sender for its work, the receiver for what it did
// with it. So the server has to answer.
func (h *Hub) addFarLink(l Link) (Link, error) {
	if isFar(l.From) && isFar(l.To) {
		return Link{}, errors.New("A link needs one team on this computer: two teams on servers cannot be linked here.")
	}
	h.far.mu.Lock()
	me := h.far.st.Hub
	h.far.mu.Unlock()
	h.far.join.Lock()
	defer h.far.join.Unlock()
	joined := map[string]FarAnswer{}
	for _, ref := range []string{l.From, l.To} {
		h.mu.Lock()
		known := h.knownLocked(ref)
		h.mu.Unlock()
		if !known {
			return Link{}, errors.New("Pick two factories that exist.")
		}
		a, err := h.farOp(h.ctx, ref, "next", FarRequest{Sub: me, Join: true})
		if err != nil {
			return Link{}, err
		}
		if isFar(ref) && (!hubID.MatchString(a.Hub) || a.Hub == me || a.Feed == "") {
			return Link{}, errors.New(h.endName(ref) + " does not answer as a team that can be linked.")
		}
		a.Name = clipOne(a.Name, 80)
		joined[ref] = a
	}
	h.far.mu.Lock()
	defer h.far.mu.Unlock()
	l, err := h.keepLink(l)
	if err != nil {
		return Link{}, err
	}
	for ref, a := range joined {
		if e := h.far.st.Ends[ref]; e == nil || e.Feed != a.Feed {
			h.far.st.Ends[ref] = &farEnd{Feed: a.Feed, Hub: a.Hub, Name: a.Name, Cursor: a.Head}
		}
	}
	h.far.st.Since[l.ID] = joined[l.From].Head
	if isFar(l.From) {
		h.far.st.Feeds[l.ID] = joined[l.From].Feed
	} else {
		h.far.st.Feeds[l.ID] = joined[l.To].Feed
	}
	if err := h.saveFar(); err != nil {
		return Link{}, err
	}
	h.notify()
	h.FarKick()
	return l, nil
}

// LeaveServer stops reading a server's teams while it can still be reached,
// before it is disconnected. What it does not hear now it is told once a
// server of that name is connected again.
func (h *Hub) LeaveServer(server string) {
	ctx, cancel := context.WithTimeout(h.ctx, 5*time.Second)
	defer cancel()
	h.far.join.Lock()
	defer h.far.join.Unlock()
	h.far.mu.Lock()
	var refs []string
	for ref := range h.far.st.Ends {
		if strings.HasPrefix(ref, server+"~") {
			refs = append(refs, ref)
		}
	}
	h.far.mu.Unlock()
	for _, ref := range refs {
		h.leave(ctx, ref)
	}
}

// leave stops reading a team's finished work. Its place is kept until its
// computer has heard it, or else it would keep every report for good. Call
// with far.join held.
func (h *Hub) leave(ctx context.Context, ref string) {
	h.far.mu.Lock()
	me := h.far.st.Hub
	h.far.mu.Unlock()
	_, err := h.farOp(ctx, ref, "next", FarRequest{Sub: me, Leave: true})
	var away *farAway
	if errors.As(err, &away) || errors.Is(err, errNotConnected) {
		return // tried again each round
	}
	h.far.mu.Lock()
	defer h.far.mu.Unlock()
	delete(h.far.st.Ends, ref)
	if err := h.saveFar(); err != nil {
		h.logFar(err)
	}
}

// DropServer removes the links with a disconnected server's teams, and what
// waited to go to or from it.
func (h *Hub) DropServer(server, name string) error {
	on := func(ref string) bool { return strings.HasPrefix(ref, server+"~") }
	h.far.mu.Lock()
	defer h.far.mu.Unlock()
	h.mu.Lock()
	var next []Link
	for _, l := range h.links {
		if !on(l.From) && !on(l.To) {
			next = append(next, l)
		}
	}
	var err error
	if len(next) != len(h.links) {
		if next == nil {
			next = []Link{}
		}
		if err = store.WriteJSON(h.linksPath(), next); err == nil {
			h.links = next
		}
	}
	h.mu.Unlock()
	if err != nil {
		return err
	}
	for _, key := range slices.Clone(h.far.st.Queue) {
		it, ok := h.loadItem(key)
		switch {
		case ok && on(it.From):
			h.dropItem(key)
			if it.Op == "work" {
				h.noteCard(key, it, "Not sent to "+it.ToName+": "+name+" was disconnected.")
			}
		case ok && on(it.To):
			h.dropItem(key)
			if it.Op == "work" {
				h.noteLocked(key, it, "Not sent to "+it.ToName+": "+name+" was disconnected.")
			}
		}
	}
	for k, s := range h.far.st.Sent {
		if on(k) || on(s.Ref) {
			delete(h.far.st.Sent, k)
		}
	}
	h.notify()
	h.FarKick()
	return h.saveFar()
}

// --- what waits ---

func (h *Hub) itemFile(key string) string { return filepath.Join(h.opt.Home, "far", key+".json") }

func (h *Hub) loadItem(key string) (farItem, bool) {
	var it farItem
	ok, err := store.ReadJSON(h.itemFile(key), &it)
	return it, ok && err == nil
}

func (h *Hub) saveItemFile(key string, it farItem) error {
	return store.WriteJSON(h.itemFile(key), it)
}

// enqueue puts an item in line to go out. Call with far.mu held.
func (h *Hub) enqueue(key string) error {
	if !slices.Contains(h.far.st.Queue, key) {
		h.far.st.Queue = append(h.far.st.Queue, key)
	}
	return h.saveFar()
}

// dropItem takes an item out of line. Call with far.mu held.
func (h *Hub) dropItem(key string) {
	h.far.st.Queue = slices.DeleteFunc(h.far.st.Queue, func(k string) bool { return k == key })
	os.Remove(h.itemFile(key))
}

func farKey(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:16])
}

// noteCard says on the laptop's card what became of work from a server.
func (h *Hub) noteCard(key string, it farItem, text string) {
	if isFar(it.From) && it.To != "" && !isFar(it.To) {
		if f := h.Factory(it.To); f != nil {
			f.NotePassedCard(key, text)
		}
	}
}

// noteLocked queues a line for the sending task of it. Call with far.mu held.
func (h *Hub) noteLocked(key string, it farItem, text string) {
	h.noteCard(key, it, text)
	k := farKey("note", key)
	n := farItem{Link: it.Link, From: it.From, To: it.From, Task: it.Task, Op: "note", Feed: it.Feed,
		Req: FarRequest{Key: k, Task: it.Task, Note: text}}
	err := h.saveItemFile(k, n)
	if err == nil {
		err = h.enqueue(k)
	}
	if err != nil {
		h.logFar(err)
	}
}

func (h *Hub) note(key string, it farItem, text string) {
	h.far.mu.Lock()
	defer h.far.mu.Unlock()
	h.noteLocked(key, it, text)
}

func (h *Hub) logFar(err error) {
	fmt.Fprintln(os.Stderr, "rig-roll: passing work between computers:", err)
}

// --- the round ---

// farRound reads what the linked teams finished and sends what waits.
func (h *Hub) farRound() {
	h.far.round.Lock()
	defer h.far.round.Unlock()
	links := h.farLinks()
	trouble := map[string]string{}
	blame := func(link string, err error) {
		var away *farAway
		if err != nil && !errors.As(err, &away) && trouble[link] == "" {
			trouble[link] = err.Error()
		}
	}
	h.farForget(links)
	// First what waits: what a team did with work is read only once rig-roll
	// knows which task it opened.
	h.farSend(blame)
	refs := map[string]bool{}
	for _, l := range links {
		refs[l.From], refs[l.To] = true, true
	}
	for ref := range refs {
		if err := h.farRead(ref); err != nil {
			for _, l := range links {
				if l.From == ref || l.To == ref {
					blame(l.ID, err)
				}
			}
		}
	}
	// A newer link to the same team moves rig-roll's place to the new feed, so
	// farRead says nothing about the older ones.
	for _, l := range links {
		if ref, stale := h.farStale(l); stale {
			blame(l.ID, h.madeAnew(ref))
		}
	}
	h.farSend(blame)
	h.mu.Lock()
	changed := !mapsEqual(h.far.trouble, trouble)
	h.far.trouble = trouble
	h.mu.Unlock()
	if changed {
		h.notify()
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// farForget stops reading the teams no link reaches any more.
func (h *Hub) farForget(links []Link) {
	used, live := map[string]bool{}, map[string]bool{}
	for _, l := range links {
		used[l.From], used[l.To], live[l.ID] = true, true, true
	}
	var gone []string
	h.far.mu.Lock()
	changed := false
	for ref := range h.far.st.Ends {
		if !used[ref] {
			gone = append(gone, ref)
		}
	}
	for id := range h.far.st.Since {
		if _, ok := h.link(id); !live[id] && !ok {
			delete(h.far.st.Since, id)
			delete(h.far.st.Feeds, id)
			changed = true
		}
	}
	for k, s := range h.far.st.Sent {
		if _, ok := h.link(s.Link); !ok {
			delete(h.far.st.Sent, k)
			changed = true
		}
	}
	if changed {
		if err := h.saveFar(); err != nil {
			h.logFar(err)
		}
	}
	h.far.mu.Unlock()
	for _, ref := range gone {
		h.far.join.Lock()
		// A link may have been made since links was read.
		if !h.farLinked(ref) {
			h.leave(h.ctx, ref)
		}
		h.far.join.Unlock()
	}
}

// farLinked says whether a link with a server's team still reaches ref: a
// link between two teams here reads no feed.
func (h *Hub) farLinked(ref string) bool {
	for _, l := range h.farLinks() {
		if l.From == ref || l.To == ref {
			return true
		}
	}
	return false
}

// farStale says the team on a server is no longer the one l was made with.
func (h *Hub) farStale(l Link) (ref string, stale bool) {
	ref = l.From
	if !isFar(ref) {
		ref = l.To
	}
	h.far.mu.Lock()
	defer h.far.mu.Unlock()
	e := h.far.st.Ends[ref]
	return ref, e != nil && e.Feed != h.far.st.Feeds[l.ID]
}

func (h *Hub) madeAnew(ref string) error {
	return errors.New(h.endName(ref) + " was made anew. Remove this link and make it again.")
}

// farRead takes a team's finished work, in order. An entry counts as taken
// once everything it leads to is on disk here.
func (h *Hub) farRead(ref string) error {
	for range 100 {
		h.far.mu.Lock()
		end, me := h.far.st.Ends[ref], h.far.st.Hub
		var at farEnd
		if end != nil {
			at = *end
		}
		h.far.mu.Unlock()
		if end == nil {
			return errors.New("rig-roll lost its place with " + h.endName(ref) + ". Remove this link and make it again.")
		}
		a, err := h.farOp(h.ctx, ref, "next", FarRequest{Sub: me, After: at.Cursor})
		if err != nil {
			return err
		}
		if a.Feed != at.Feed {
			return h.madeAnew(ref)
		}
		if a.Entry == nil || a.Entry.Seq <= at.Cursor {
			return nil
		}
		if err := h.farTake(ref, at, *a.Entry); err != nil {
			return err
		}
		h.far.mu.Lock()
		if e := h.far.st.Ends[ref]; e != nil && e.Feed == at.Feed {
			e.Cursor = a.Entry.Seq
			err = h.saveFar()
		}
		h.far.mu.Unlock()
		if err != nil {
			return err
		}
	}
	h.FarKick()
	return nil
}

var taskID = regexp.MustCompile(`^T-[0-9]{1,9}$`)

// checked cuts an entry down to what is taken from another computer: nothing
// in it names a team or a link here.
func checked(e factory.Passed) factory.Passed {
	e.Title = clipOne(e.Title, 200)
	if r := []rune(e.Report); len(r) > 50000 {
		e.Report = string(r[:50000]) + "\n…"
	}
	e.Nothing = clipOne(e.Nothing, 500)
	e.Chain = e.Chain[max(0, len(e.Chain)-50):]
	e.Chain = slices.DeleteFunc(e.Chain, func(s string) bool { return len(s) > 100 })
	var files []factory.PassedFile
	total := 0
	for _, f := range e.Files {
		if len(files) == factory.PassedMaxFiles || len(f.Data) > factory.PassedMaxFile || total+len(f.Data) > factory.PassedMaxAll {
			e.Left = append(e.Left, factory.LeftFile{Name: f.Name, Why: "it is over the size limit"})
			continue
		}
		total += len(f.Data)
		f.Name = clipOne(f.Name, 300)
		files = append(files, f)
	}
	e.Files = files
	e.Left = e.Left[:min(len(e.Left), 50)]
	return e
}

// farTake passes one finished task along the links from its team.
func (h *Hub) farTake(ref string, at farEnd, e factory.Passed) error {
	if !taskID.MatchString(e.Task) {
		return nil
	}
	e = checked(e)
	h.far.mu.Lock()
	me := h.far.st.Hub
	sent, wasSent := h.far.st.Sent[ref+"/"+e.Task]
	feed := h.far.st.Feeds[sent.Link]
	h.far.mu.Unlock()
	if e.Nothing != "" {
		// Told only where this task's work came over one of these links.
		if wasSent {
			h.note(farKey("nothing", ref, at.Feed, fmt.Sprint(e.Seq)), farItem{Link: sent.Link, From: sent.Ref, Task: sent.Task, Feed: feed},
				fmt.Sprintf("%s %s had nothing to do: %s", h.endName(ref), e.Task, e.Nothing))
		}
		return nil
	}
	srcHub := me
	if isFar(ref) {
		srcHub = at.Hub
	}
	chain := rebase(e.Chain, srcHub, me)
	// The sender is in the chain whatever it says of itself.
	_, team, far := strings.Cut(ref, "~")
	if !far {
		team = ref
	}
	if self := rebase([]string{team}, srcHub, me)[0]; !contains(chain, self) {
		chain = append(chain, self)
	}
	for _, l := range h.farLinks() {
		h.far.mu.Lock()
		since, known := h.far.st.Since[l.ID]
		anew := isFar(ref) && h.far.st.Feeds[l.ID] != at.Feed
		h.far.mu.Unlock()
		if l.From != ref || !known || anew || e.Seq <= since {
			continue
		}
		if err := h.farPass(l, at, e, chain); err != nil {
			return err
		}
	}
	return nil
}

func (h *Hub) farPass(l Link, at farEnd, e factory.Passed, chain []string) error {
	h.far.mu.Lock()
	me := h.far.st.Hub
	toHub, toTeam := me, l.To
	if server, team, far := strings.Cut(l.To, "~"); far {
		end := h.far.st.Ends[l.To]
		if end == nil || server == "" {
			h.far.mu.Unlock()
			return nil
		}
		toHub, toTeam = end.Hub, team
	}
	feed := h.far.st.Feeds[l.ID]
	h.far.mu.Unlock()
	fromName, toName := h.endName(l.From), h.endName(l.To)
	key := farKey("work", l.From, at.Feed, fmt.Sprint(e.Seq), l.ID)
	it := farItem{Link: l.ID, From: l.From, Task: e.Task, To: l.To, ToName: toName, Op: "work", Feed: feed}
	destKey := toTeam
	if toHub != me {
		destKey = toHub + ":" + toTeam
	}
	if contains(chain, destKey) {
		h.note(key, it, "Not sent to "+toName+": the work came from there.")
		return nil
	}
	origin := factory.Origin{Factory: l.From, FactoryName: fromName, Task: e.Task, Chain: rebase(chain, me, toHub)}
	if !isFar(l.From) {
		origin.Factory, origin.FactoryName = me+":"+l.From, fromName+" on the owner's computer"
	}
	d := factory.Done{ID: e.Task, Title: e.Title, Report: e.Report}
	it.Req = FarRequest{Key: key, From: origin, Title: fmt.Sprintf("From %s %s: %s", origin.FactoryName, e.Task, e.Title),
		Text:  handoverText(origin.FactoryName, "", d, l.Prompt) + farPaths,
		Files: e.Files, Left: e.Left}
	if err := h.saveItemFile(key, it); err != nil {
		return err
	}
	if !l.Ask {
		h.far.mu.Lock()
		defer h.far.mu.Unlock()
		return h.enqueue(key)
	}
	q := fmt.Sprintf("Send %s %s's result to %s's Lead?", fromName, e.Task, toName)
	if !isFar(l.From) {
		q = fmt.Sprintf("Send %s's result to %s's Lead?", e.Task, toName)
	}
	q += " Your instruction: " + l.Prompt
	ev := []string{fmt.Sprintf("%s: %s", e.Task, e.Title), "Report: " + firstLine(e.Report)}
	if n := len(e.Files); n > 0 {
		ev = append(ev, fmt.Sprintf("%d of the files it names go with it.", n))
	}
	ev = append(ev, "The report may hold text from the web.", "Yes sends it now. No keeps it here. Your own words go along as a note.")
	ho := factory.Handover{Link: l.ID, To: l.To, ToName: toName, Key: key, Chain: origin.Chain}
	if !isFar(l.From) {
		f := h.Factory(l.From)
		if f == nil {
			return errors.New(fromName + " is not running.")
		}
		if _, err := f.RaiseLinkCard(e.Task, q, ev, ho); err != nil {
			h.note(key, it, "Could not ask whether to send this to "+toName+": "+err.Error())
		}
		return nil
	}
	// Work from a server: the card is here, where only the owner answers it.
	f, why := h.running(l.To)
	if f == nil {
		return errors.New(strings.TrimSpace(toName + " is not running. " + why))
	}
	if err := f.RaisePassedCard(fmt.Sprintf("Work from %s %s", fromName, e.Task), q, cardHolds(fromName, e), ev, ho); err != nil {
		return err
	}
	h.notify()
	return nil
}

// cardHolds is what the owner reads before he lets server work through: the
// report as it will be sent, quoted, and the files with it and left out.
func cardHolds(fromName string, e factory.Passed) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s reported:\n\n> %s\n", fromName, e.Task, strings.ReplaceAll(strings.TrimSpace(e.Report), "\n", "\n> "))
	if len(e.Files) > 0 {
		b.WriteString("\nFiles that go with it:\n")
		for _, f := range e.Files {
			fmt.Fprintf(&b, "- `%s`\n", clipOne(f.Name, 200))
		}
	}
	if len(e.Left) > 0 {
		b.WriteString("\nNamed in the report and not sent:\n")
		for _, l := range e.Left {
			fmt.Fprintf(&b, "- `%s`: %s\n", clipOne(l.Name, 200), clipOne(l.Why, 200))
		}
	}
	return b.String()
}

// farPaths ends the first message of work from another computer.
const farPaths = "\n\nPaths, folders and branches named in the report are on the other computer and cannot be opened from here."

// farAnswer acts on the owner's answer to the card of passed work.
func (h *Hub) farAnswer(d factory.Decision) {
	key := d.Handover.Key
	it, ok := h.loadItem(key)
	if !ok {
		return
	}
	defer h.FarKick()
	h.far.mu.Lock()
	defer h.far.mu.Unlock()
	if _, live := h.link(it.Link); !live {
		os.Remove(h.itemFile(key))
		h.noteLocked(key, it, "Not sent to "+it.ToName+": the link was removed.")
		return
	}
	switch d.Answer {
	case "yes", "other":
		if d.Answer == "other" {
			it.Req.Text += "\n\nThe owner adds: " + d.Text
			if err := h.saveItemFile(key, it); err != nil {
				h.logFar(err)
			}
		}
		if err := h.enqueue(key); err != nil {
			h.logFar(err)
		}
	default:
		os.Remove(h.itemFile(key))
		h.noteLocked(key, it, "Not sent to "+it.ToName+".")
	}
}

// farSend sends what waits, in order for each team it goes to.
func (h *Hub) farSend(blame func(string, error)) {
	blocked := map[string]bool{}
	for i := 0; ; {
		h.far.mu.Lock()
		if i >= len(h.far.st.Queue) {
			h.far.mu.Unlock()
			return
		}
		key := h.far.st.Queue[i]
		h.far.mu.Unlock()
		it, ok := h.loadItem(key)
		l, live := h.link(it.Link)
		if !ok || it.Op == "work" && !live {
			h.far.mu.Lock()
			h.dropItem(key)
			if ok {
				h.noteLocked(key, it, "Not sent to "+it.ToName+": the link was removed.")
			}
			if err := h.saveFar(); err != nil {
				h.logFar(err)
			}
			h.far.mu.Unlock()
			continue
		}
		at := it.To + " " + it.Feed // an old link's work never holds up a new one's
		if blocked[at] {
			i++
			continue
		}
		if it.Op == "work" {
			it.Req.Into = l.Into // the lane set when it is passed on counts
		}
		a, err := h.farDeliver(it)
		var away *farAway
		if err != nil && it.Op == "note" && !errors.As(err, &away) {
			h.far.mu.Lock()
			h.dropItem(key) // the server or its team is gone: nobody to tell
			if err := h.saveFar(); err != nil {
				h.logFar(err)
			}
			h.far.mu.Unlock()
			continue
		}
		if err != nil {
			blame(it.Link, err)
			blocked[at] = true
			i++
			continue
		}
		h.far.mu.Lock()
		h.dropItem(key)
		if it.Op == "work" {
			switch {
			case a.Refused != "":
				h.noteLocked(key, it, a.Refused)
			case !taskID.MatchString(a.Task):
				h.noteLocked(key, it, "Sent to "+it.ToName+"'s Lead.")
			default:
				h.far.st.Sent[it.To+"/"+a.Task] = farSent{Ref: it.From, Task: it.Task, Link: it.Link}
				if l.Into == factory.LaneBacklog {
					h.noteLocked(key, it, "Put in "+it.ToName+"'s Backlog as "+a.Task+".")
				} else {
					h.noteLocked(key, it, "Sent to "+it.ToName+"'s Lead as "+a.Task+".")
				}
			}
		}
		if err := h.saveFar(); err != nil {
			h.logFar(err)
		}
		h.far.mu.Unlock()
	}
}

// farDeliver sends one item. Change can point a server's id at another
// computer, so a team there is first asked whether it is still the linked one.
func (h *Hub) farDeliver(it farItem) (FarAnswer, error) {
	if isFar(it.To) {
		h.far.mu.Lock()
		me := h.far.st.Hub
		h.far.mu.Unlock()
		// After the last entry there can be: nothing is read or marked as read.
		a, err := h.farOp(h.ctx, it.To, "next", FarRequest{Sub: me, After: math.MaxInt32 - 1})
		if err == nil && a.Feed != it.Feed {
			err = h.madeAnew(it.To)
		}
		if err != nil {
			return FarAnswer{}, err
		}
	}
	return h.farOp(h.ctx, it.To, it.Op, it.Req)
}
