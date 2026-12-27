package factory

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"rigroll/internal/store"
)

// talkLimit is how many messages members may send each other in one
// conversation without a word from the owner before delivery pauses.
const talkLimit = 20

// Note is one thing a member keeps across sessions.
type Note struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	At   string `json:"at"`
	// Until: the task whose merge ends the note (memory.go).
	Until string `json:"until,omitempty"`
}

// ToolInfo is one tool a member's Pi has, as the member's Pi reported it.
type ToolInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Parameters  string `json:"parameters,omitempty"`
	Source      string `json:"source,omitempty"`
	Active      bool   `json:"active"` // Pi declares it to the model
}

func (f *Factory) notesPath(member string) string {
	return filepath.Join(f.dir, "notes", member+".json")
}

// Notes lists a member's notes, none when ReadNotes cannot.
func (f *Factory) Notes(member string) []Note {
	ns, _ := f.ReadNotes(member)
	return ns
}

// ReadNotes lists a member's notes, or says that their file is damaged, so
// that nothing writes over it.
func (f *Factory) ReadNotes(member string) ([]Note, error) {
	var ns []Note
	if _, err := store.ReadJSON(f.notesPath(member), &ns); err != nil {
		return []Note{}, fmt.Errorf("The notes file %s is damaged and cannot be read (%w). rig-roll leaves it as it is until it is fixed or moved away.", f.notesPath(member), err)
	}
	if ns == nil {
		ns = []Note{}
	}
	return ns, nil
}

// AddNote keeps a plain note someone else (the owner or the Lead) gives a
// member. It is not in the prompt: see noteFromOthers.
func (f *Factory) AddNote(member, text string) (Note, error) {
	return f.addNote(member, Note{Text: text}, true)
}

// RemoveNote drops one of a member's notes for someone else, the owner or
// the Lead: see noteFromOthers.
func (f *Factory) RemoveNote(member, id string) error {
	return f.removeNote(member, id, true)
}

// RemoveOwnNote drops a note the member removes itself. It knows that from
// its session, so its Pi goes on as it is.
func (f *Factory) RemoveOwnNote(member, id string) error {
	return f.removeNote(member, id, false)
}

func (f *Factory) removeNote(member, id string, others bool) error {
	f.notesMu.Lock()
	defer f.notesMu.Unlock()
	ns, err := f.ReadNotes(member)
	if err != nil {
		return err
	}
	out := ns[:0]
	found := false
	var gone Note
	for _, x := range ns {
		if x.ID == id {
			found, gone = true, x
			continue
		}
		out = append(out, x)
	}
	if !found {
		return fmt.Errorf("There is no note %s.", id)
	}
	if err := store.WriteJSON(f.notesPath(member), out); err != nil {
		return err
	}
	if others {
		f.noteFromOthers(member, "Your note "+id+" was removed: "+ClipRunes(gone.Text, 200))
	}
	f.changed()
	return nil
}

// conversationOf finds the conversation an item belongs to.
func (f *Factory) conversationOf(id string) *Item {
	it := f.items[id]
	if it == nil || it.Kind == "conversation" {
		return it
	}
	return f.items[it.Parent]
}

// currentConversation is the conversation a member is working for: the
// one named, or the one its current stage belongs to.
func (f *Factory) currentConversation(m *Member, about string) *Item {
	if c := f.conversationOf(about); c != nil {
		return c
	}
	m.mu.Lock()
	cur := m.current
	m.mu.Unlock()
	return f.conversationOf(cur)
}

// MessageMember delivers one member's message to another (spec section 7).
// from is the sender's copy (or role); to is a role, which the message
// reaches on the copy on the task it is about (or the role's chat when it
// is about none), or one copy by its own name.
func (f *Factory) MessageMember(from, to, text, about string, endCommand ...bool) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", errors.New("The message is empty.")
	}
	f.mu.Lock()
	src := f.member(from)
	var direct *Member // to names one copy
	dstRole := f.role(to)
	if dstRole == nil {
		if direct = f.copyNamed(to); direct != nil {
			dstRole = direct.role
			if direct.aside {
				direct = nil // a message goes to the Lead
			}
		}
	}
	stopped := f.stoppedCopy(to)
	f.mu.Unlock()
	if src == nil {
		return "", fmt.Errorf("There is no member %q.", from)
	}
	if stopped != nil {
		return "", stopped
	}
	ending := len(endCommand) > 0 && endCommand[0]
	if ending && src.Name != f.Lead() {
		return "", errors.New("Only the Lead can end a member's command. Send the message without end_command.")
	}
	if dstRole == nil {
		return "", fmt.Errorf("There is no member %q. The members are: %s.", to, strings.Join(f.MemberNames(), ", "))
	}
	if direct == src || direct == nil && dstRole == src.role && len(dstRole.copies) == 1 {
		return "", errors.New("That is you.")
	}
	from, to = src.Name, dstRole.Name
	f.mu.Lock()
	if f.overLimit() {
		err := f.errSpendLimit()
		f.mu.Unlock()
		return "", err
	}
	if err := f.closedTo(about); err != nil {
		f.mu.Unlock()
		return "", err
	}
	conv := f.currentConversation(src, about)
	skip := ""
	if direct == nil && dstRole == src.role {
		// To its own role: never to itself. The copy on the task is the
		// sender, so there is no one else to give it to.
		skip = src.Copy
		if conv != nil && f.busy[src.Copy] == conv.ID {
			f.mu.Unlock()
			return "", errors.New("That is you.")
		}
	}
	prefix := ""
	if conv != nil {
		if d := conv.pending(); d != nil && d.Kind == "talk" {
			f.mu.Unlock()
			return "", fmt.Errorf("Delivery is paused: the members sent %d messages in %s without a word from the owner, and the owner has been asked whether you may go on.", talkLimit, conv.ID)
		}
		conv.Talk++
		if conv.Talk > talkLimit {
			d := &Decision{Kind: "talk", Question: fmt.Sprintf("The team has sent %d messages to each other in %s without a word from you. Let them go on?", talkLimit, conv.ID),
				Evidence: []string{"Yes lets them send another " + fmt.Sprint(talkLimit) + ".", "No keeps delivery paused until you write in this task."}}
			if f.st.Config.Auto && autoAnswers(conv, "talk") < autoLimit {
				d.ID = f.nextID("D")
				f.saveState() // the id counter, so no later card reuses D-n
				conv.Decisions = append(conv.Decisions, d)
				f.autoAnswer(conv, d)
				conv.Talk = 1 // this message counts toward the next round
			} else {
				f.raiseCard(conv, d)
				f.mu.Unlock()
				f.changed()
				return "", fmt.Errorf("Delivery is paused: the owner has been asked (%s) whether the team may go on talking.", d.ID)
			}
		}
		conv.Blocks = append(conv.Blocks, Block{Who: from, To: to, Text: text, At: now()})
		f.saveItem(conv)
		prefix = " about " + conv.ID + " " + conv.Title
	}
	srcName, srcAddr := f.workerLabel(src), src.Name
	if srcName != src.displayName() {
		srcAddr = src.Copy // a role with several copies: the reply finds this one
	}
	dstName := f.memberName(to)
	if direct != nil {
		dstName = direct.copyLabel()
	}
	given := func() {}
	if ending && direct == nil && to != f.Lead() {
		// The copy is picked here, so that its commands can be ended.
		if direct = f.routeCopySkip(dstRole, idOf(conv), skip); direct != nil {
			given = f.reserve(direct)
		}
		if direct != nil && conv != nil {
			direct.mu.Lock()
			direct.current = conv.ID
			direct.mu.Unlock()
		}
	}
	f.mu.Unlock()
	f.emit(Event{Kind: "msg", Member: to, Text: text, From: from, About: idOf(conv)})
	f.emit(Event{Kind: "note", Member: from, Copy: src.Copy, Text: "Sent to " + dstName + ": " + ClipRunes(text, 300)})
	msg := fmt.Sprintf("From %s (%s)%s:\n\n%s\n\nIf %s needs an answer, reply with the message_member tool.", srcName, srcAddr, prefix, text, srcName)
	ended := ""
	switch {
	case to == f.Lead():
		// The Lead takes it as a turn of its own, in order.
		f.queueLeadNote(idOf(conv), "member", msg, "", false, nil)
	case direct != nil:
		var err error
		if ending {
			ended, err = direct.sayEnding(msg, given)
		} else {
			err = direct.say(msg, "")
		}
		if err != nil {
			return "", err
		}
		if conv != nil {
			direct.mu.Lock()
			if direct.current == "" {
				direct.current = conv.ID
			}
			direct.mu.Unlock()
		}
	default:
		queued, err := f.deliverFrom(to, idOf(conv), msg, "", nil, skip)
		if err != nil {
			return "", err
		}
		if queued != "" {
			f.changed()
			if ending {
				ended = " No command was ended: the message waits for a free copy."
			}
			return "Queued for " + dstName + ": all copies are busy. It is given to the first that is free." + ended, nil
		}
	}
	f.changed()
	return strings.TrimSpace("Delivered to " + dstName + ". " + ended), nil
}

func idOf(it *Item) string {
	if it == nil {
		return ""
	}
	return it.ID
}

// raiseCard puts a card that is not part of the blueprint run on an item.
// Call with f.mu held.
func (f *Factory) raiseCard(it *Item, d *Decision) {
	d.ID = f.nextID("D")
	it.Decisions = append(it.Decisions, d)
	f.setState(it, "waiting")
	it.Summary = d.Question
	f.holdForLead(it, d) // auto mode: the Lead settles it if it may
	f.saveItem(it)
	f.saveState()
}

// AskOwner puts a member's question to the owner as a decision card. The
// answer is sent back to the member. In auto mode a question from a member
// other than the Lead goes to the Lead first, who answers it with
// CardAnswer or passes it on; the owner can still answer it themselves.
func (f *Factory) AskOwner(member, question string, evidence []string, about string) (string, error) {
	question = strings.TrimSpace(question)
	if question == "" {
		return "", errors.New("The question is empty.")
	}
	m := f.Member(member)
	if m == nil {
		return "", fmt.Errorf("There is no member %q.", member)
	}
	member = m.Name // the card belongs to the role: any copy can take its answer
	f.mu.Lock()
	if err := f.closedTo(about); err != nil {
		f.mu.Unlock()
		return "", err
	}
	conv := f.currentConversation(m, about)
	target := conv
	if target == nil && about != "" {
		target = f.items[about]
	}
	if target == nil {
		f.mu.Unlock()
		return "", errors.New("Name the task or item this is about (about: \"T-1\"); you are not working on one now.")
	}
	var ev []string
	for _, e := range evidence {
		if e = strings.TrimSpace(e); e != "" {
			ev = append(ev, e)
		}
	}
	d := &Decision{Kind: "ask", From: member, Question: question, Evidence: ev, Stage: f.askStage(target, m)}
	comes := "comes to you as a message"
	if d.Stage != "" {
		comes = "starts your next turn in this stage, which waits for it"
	}
	if f.st.Config.Auto && member != f.def.Foreman && f.member(f.def.Foreman) != nil {
		d.To = "lead"
	}
	f.raiseCard(target, d)
	if d.To == "lead" {
		target.Blocks = append(target.Blocks, Block{Who: member, To: f.def.Foreman, Text: "Question for the Lead (" + d.ID + "): " + question, At: now()})
		target.Summary = "Waiting on the Lead: " + question
		f.saveItem(target)
		var b strings.Builder
		fmt.Fprintf(&b, "[%s] %s asks (card %s): %s\n", target.ID, f.workerLabel(m), d.ID, question)
		if len(ev) > 0 {
			b.WriteString("Facts:\n")
			for _, e := range ev {
				b.WriteString("- " + e + "\n")
			}
		}
		fmt.Fprintf(&b, "\nAuto mode is on, so you decide this for the owner. Answer with card_answer (card %s, answer yes, no, or other with your own words in text). Only if it truly needs the owner, pass it on with answer \"owner\".", d.ID)
		msg, about := b.String(), target.ID
		f.mu.Unlock()
		f.emit(Event{Kind: "msg", Member: f.def.Foreman, From: member, Text: "Question (" + d.ID + "): " + question, About: about})
		f.queueLeadNote(about, "card", msg, "", false, nil)
		return fmt.Sprintf("The Lead has been asked (%s on %s): auto mode is on, so it decides for the owner. The answer %s, and counts as the owner's. If your next step depends on it, end your turn now and wait; do only work that is independent of the answer.", d.ID, target.ID, comes), nil
	}
	if d.To == "parent" {
		up := leadOf(d.Up)
		f.saveItem(target)
		f.mu.Unlock()
		f.changed()
		return fmt.Sprintf("%s has been asked (%s on %s): the team that gave this work answers for the owner. The answer %s, and counts as the owner's. If your next step depends on it, end your turn now and wait; do only work that is independent of the answer.", up, d.ID, target.ID, comes), nil
	}
	target.Blocks = append(target.Blocks, Block{Who: member, To: "you", Text: "Question for you (" + d.ID + "): " + question, At: now()})
	f.saveItem(target)
	f.mu.Unlock()
	f.changed()
	return fmt.Sprintf("The owner has been asked (%s on %s). Their answer %s. If your next step depends on it (and anything you were told to do only after asking does), end your turn now and wait; do only work that is independent of the answer.", d.ID, target.ID, comes), nil
}

// FileRef is a file a member points the owner to.
type FileRef struct {
	Path    string `json:"path"`
	Caption string `json:"caption"`
}

// SendFile shows the owner a file a member made or found. The path must be
// inside the project or the factory's own folder. about is the task or item it
// stands on, "" for the current one; phoneLimit is the largest file the
// paired phone takes, 0 with none.
func (f *Factory) SendFile(member, path, caption, about string, phoneLimit int) (string, error) {
	m := f.Member(member)
	if m == nil {
		return "", fmt.Errorf("There is no member %q.", member)
	}
	member = m.Name
	if !filepath.IsAbs(path) {
		// Relative to the folder the member's Pi runs in.
		m.mu.Lock()
		dir := m.dir
		m.mu.Unlock()
		if dir == "" {
			dir = f.work
		}
		path = filepath.Join(dir, path)
	}
	abs, err := f.Inside(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("There is no file %s.", abs)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a file, so it cannot be shown.", abs)
	}
	caption, about = strings.TrimSpace(caption), strings.TrimSpace(about)
	f.mu.Lock()
	var conv *Item
	if about == "" {
		conv = f.currentConversation(m, "")
	} else if err := f.closedTo(about); err != nil {
		f.mu.Unlock()
		return "", err
	} else if conv = f.conversationOf(about); conv == nil {
		// Not the task worked on last: the owner would look in the wrong place.
		err := f.noItem("item", about)
		f.mu.Unlock()
		return "", err
	}
	where := "in your live session (it stands on no task)"
	if conv != nil {
		where = "on " + conv.ID
		conv.Blocks = append(conv.Blocks, Block{Who: member, To: "you", Text: caption, Files: []string{abs}, At: now()})
		f.saveItem(conv)
	}
	phone := f.forPhone(member, abs, caption, info.Size(), phoneLimit)
	f.mu.Unlock()
	f.emit(Event{Kind: "file", Member: member, Copy: m.Copy, Text: caption, Raw: abs})
	f.changed()
	return "The owner can see " + abs + " on the page, " + where + ". " + phone, nil
}

// Inside makes a path absolute, resolves its links, and checks that it is
// inside the project or the factory's own folder.
func (f *Factory) Inside(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("There is no file %s.", abs)
	}
	for _, root := range []string{f.Project, f.dir} {
		r, err := filepath.EvalSymlinks(root)
		if err != nil {
			continue
		}
		if rel, err := filepath.Rel(r, real); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return real, nil
		}
	}
	return "", fmt.Errorf("%s is outside the project, so it cannot be shown.", abs)
}

// UpdateItem lets a member change the state or summary of its own item.
func (f *Factory) UpdateItem(member, id, state, summary string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	it := f.items[id]
	if it == nil {
		return "", f.noItem("item", id)
	}
	if it.Member != member && member != f.def.Foreman {
		return "", fmt.Errorf("%s belongs to %s; only it or the Lead can change it.", id, it.Member)
	}
	switch state {
	case "":
	case "open", "done":
		if it.Kind == "conversation" {
			return "", errors.New("Tasks are opened and closed by the owner and by rig-roll's run, not by item_update. To close a task that is stuck out of line, use task_stop.")
		}
		if err := retroCard(it); err != nil {
			return "", err
		}
		f.setState(it, state)
	default:
		return "", errors.New("The state is open or done.")
	}
	if s := strings.TrimSpace(summary); s != "" {
		it.Summary = ClipRunes(s, 300)
	}
	it.Updated = now()
	f.saveItem(it)
	f.emit(Event{Kind: "item", Item: f.summaryOf(it)})
	return "Updated " + id + ".", nil
}

// CreateTask lets the Lead start a new task, for example to split one
// message from the owner into several.
func (f *Factory) CreateTask(member, title, text, about string) (string, error) {
	return f.CreateTaskIn(member, title, text, about, "")
}

// CreateTaskIn is CreateTask into a lane: waiting (or "") puts the task in
// line, backlog keeps it for later. While a task it needs is not merged, one
// for the line sits in Blocked (needs.go).
func (f *Factory) CreateTaskIn(member, title, text, about, lane string, needs ...string) (string, error) {
	return f.CreateTaskMarked(member, title, text, about, lane, false, needs...)
}

// CreateTaskMarked is CreateTaskIn that can mark the task not for merging.
func (f *Factory) CreateTaskMarked(member, title, text, about, lane string, noMerge bool, needs ...string) (string, error) {
	if member != f.def.Foreman {
		return "", errors.New("Only the Lead can create tasks.")
	}
	lane, err := newTaskLane(lane)
	if err != nil {
		return "", err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", errors.New("Say what the task is.")
	}
	// The title comes from the message itself, before the line that says
	// which task it was split from.
	if title = strings.TrimSpace(title); title == "" {
		title = text
	}
	if about = strings.TrimSpace(about); about != "" {
		text = f.Named("Made by the Lead, split from ") + about + ":\n\n" + text
	}
	f.mu.Lock()
	if err = f.partsHold(); err == nil {
		needs, err = f.checkNeeds("", needs)
	}
	if err == nil && noMerge {
		err = f.canMark(nil, true)
	}
	f.mu.Unlock()
	if err != nil {
		return "", err
	}
	f.mu.Lock()
	id := f.openTask(lane, text, title, member, nil, nil, func(x *Item) { x.NoMerge = noMerge }, needs...)
	f.mu.Unlock()
	f.wakeEngine()
	it, _ := f.Item(id)
	sum := ""
	if it != nil {
		sum = " " + it.Summary
	}
	return "Created " + id + "." + sum, nil
}

// SetTools records the tools a member's Pi reported.
func (f *Factory) SetTools(member string, tools []ToolInfo) {
	sort.Slice(tools, func(i, j int) bool { return tools[i].Name < tools[j].Name })
	f.mu.Lock()
	if ms := f.st.Members[member]; ms != nil {
		ms.Tools = tools
		f.saveState()
	}
	f.mu.Unlock()
	f.changed()
}

// MaxUpload is the largest file the owner can attach.
const MaxUpload = 20 << 20

// ErrUploadTooLarge says so.
var ErrUploadTooLarge = fmt.Errorf("The file is larger than %d MB.", MaxUpload>>20)

// Upload keeps a file the owner attached in the factory's folder and
// returns its path.
func (f *Factory) Upload(name string, data []byte) (string, error) {
	if len(data) > MaxUpload {
		return "", ErrUploadTooLarge
	}
	base := filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	var clean strings.Builder
	for _, r := range base {
		if r == '.' || r == '-' || r == '_' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			clean.WriteRune(r)
		} else {
			clean.WriteRune('-')
		}
	}
	n := strings.TrimLeft(clean.String(), ".")
	if n == "" {
		n = "file"
	}
	path := filepath.Join(f.dir, "uploads", time.Now().UTC().Format("20060102-150405")+"-"+n)
	if err := store.WriteFile(path, data); err != nil {
		return "", err
	}
	return path, nil
}

// attach checks the owner's attachments, names them in the message, and
// reads the pictures for a model that takes images. marks, when given, has
// one number per file: N for the picture the text calls [image-N], 0 for a
// file with no marker. Marked files are listed first, in marker order (the
// page numbers markers in the order they stand in the text), each beside
// its marker; the rest follow as sent.
func (f *Factory) attach(m *Member, text string, files []string, marks []int) (string, []image, error) {
	files, marks, err := byMarks(files, marks)
	if err != nil {
		return "", nil, err
	}
	var images []image
	var b strings.Builder
	b.WriteString(text)
	b.WriteString("\n\nThe owner attached:")
	// Whether the model takes images is known once its Pi has started.
	if err := m.ensure(); err != nil {
		return "", nil, err
	}
	m.mu.Lock()
	takesImages := m.images
	m.mu.Unlock()
	for i, p := range files {
		abs, err := f.Inside(p)
		if err != nil {
			return "", nil, err
		}
		if marks[i] > 0 {
			fmt.Fprintf(&b, "\n- [image-%d] %s", marks[i], abs)
		} else {
			fmt.Fprintf(&b, "\n- %s", abs)
		}
		mime := PictureTypes[strings.ToLower(filepath.Ext(abs))]
		if mime != "" && takesImages {
			data, err := os.ReadFile(abs)
			if err != nil {
				return "", nil, err
			}
			images = append(images, image{Type: "image", Data: base64.StdEncoding.EncodeToString(data), MimeType: mime})
			b.WriteString(" (shown to you as an image)")
		}
	}
	return strings.TrimSpace(b.String()), images, nil
}

// byMarks checks the markers of the attached files and puts the marked
// files first, in marker order. With no marks every file is unmarked.
func byMarks(files []string, marks []int) ([]string, []int, error) {
	if marks == nil {
		return files, make([]int, len(files)), nil
	}
	if len(marks) != len(files) {
		return nil, nil, errors.New("The page sent a marker list that does not match the attached files. Reload the page and try again.")
	}
	seen := map[int]bool{}
	idx := make([]int, len(files))
	for i, n := range marks {
		if n < 0 || (n > 0 && seen[n]) {
			return nil, nil, fmt.Errorf("The marker [image-%d] points at more than one file, or is not a number above 0. Reload the page and try again.", n)
		}
		seen[n] = true
		idx[i] = i
	}
	sort.SliceStable(idx, func(x, y int) bool {
		a, b := marks[idx[x]], marks[idx[y]]
		if a == 0 || b == 0 {
			return a != 0 && b == 0
		}
		return a < b
	})
	outF := make([]string, len(files))
	outM := make([]int, len(files))
	for i, j := range idx {
		outF[i], outM[i] = files[j], marks[j]
	}
	return outF, outM, nil
}

// UploadPath is the path of an uploaded file by its name, or "" when there
// is no such upload.
func (f *Factory) UploadPath(name string) string {
	if name == "" || name != filepath.Base(name) || strings.HasPrefix(name, ".") {
		return ""
	}
	p := filepath.Join(f.dir, "uploads", name)
	if st, err := os.Stat(p); err != nil || !st.Mode().IsRegular() {
		return ""
	}
	return p
}
