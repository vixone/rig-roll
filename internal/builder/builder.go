// Package builder is rig-roll's builder agent: one Pi agent for the hub
// that talks with the owner in the new factory and add member dialogs and
// proposes teams. It cannot write files; rig-roll writes what the owner
// confirms, after checking it.
package builder

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"rigroll/internal/hub"
	"rigroll/internal/pirun"
	"rigroll/internal/store"
)

//go:embed tools.ts
var toolsExtension []byte

//go:embed prompt.md
var systemPrompt string

//go:embed skills
var skillsFS embed.FS

// Tools are the builder's own tools, from its extension.
var Tools = []string{"list_templates", "inspect_project", "propose_factory", "propose_member"}

// Options say how the builder starts.
type Options struct {
	Hub   *hub.Hub
	URL   string // the server, for the builder's tools to call back
	Token string // the builder's tools present it
}

// Message is one line of a dialog.
type Message struct {
	Who  string `json:"who"` // you | builder | note | error
	Text string `json:"text"`
}

// Chat is one dialog with the builder.
type Chat struct {
	ID       string    `json:"id"`
	Kind     string    `json:"kind"`              // factory | member
	Factory  string    `json:"factory,omitempty"` // member: the factory it is for
	Messages []Message `json:"messages"`
	Partial  string    `json:"partial,omitempty"`
	Thinking bool      `json:"thinking"`
	Proposal *Proposal `json:"proposal,omitempty"`
	Result   string    `json:"result,omitempty"` // the factory or member made from it
	proposed int
}

// Builder is the hub's builder agent.
type Builder struct {
	opt  Options
	dir  string
	mu   sync.Mutex
	n    int
	chat map[string]*Chat
	proc *pirun.Proc
	on   string // the chat the running Pi is for
	idle chan struct{}
}

// New makes the builder. Its Pi starts when a dialog first needs it.
func New(opt Options) (*Builder, error) {
	b := &Builder{opt: opt, dir: filepath.Join(opt.Hub.Home(), "builder"), chat: map[string]*Chat{}}
	if err := os.MkdirAll(filepath.Join(b.dir, "sessions"), 0o755); err != nil {
		return nil, err
	}
	return b, nil
}

// Open starts a dialog.
func (b *Builder) Open(kind, factoryID string) (*Chat, error) {
	switch kind {
	case "factory":
	case "member":
		if b.opt.Hub.Factory(factoryID) == nil {
			return nil, fmt.Errorf("There is no factory %q.", factoryID)
		}
	default:
		return nil, errors.New("The dialog is for a new factory or a new member.")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.n++
	c := &Chat{ID: fmt.Sprintf("%s-%d", time.Now().UTC().Format("20060102-150405"), b.n), Kind: kind, Factory: factoryID, Messages: []Message{}}
	b.chat[c.ID] = c
	return c, nil
}

// Get is a copy of a dialog as it stands.
func (b *Builder) Get(id string) (*Chat, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	c := b.chat[id]
	if c == nil {
		return nil, false
	}
	cp := *c
	cp.Messages = append([]Message(nil), c.Messages...)
	return &cp, true
}

// Say sends the owner's words to the builder. The answer arrives in the
// dialog; the page reads it with Get.
func (b *Builder) Say(id, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.New("There is nothing to send.")
	}
	b.mu.Lock()
	c := b.chat[id]
	if c == nil {
		b.mu.Unlock()
		return errors.New("This dialog has ended. Open it again.")
	}
	if c.Thinking {
		b.mu.Unlock()
		return errors.New("The builder is still answering.")
	}
	if b.on != "" && b.on != id && b.busyLocked() {
		b.mu.Unlock()
		return errors.New("The builder is answering in another dialog. Try again in a moment.")
	}
	first := len(c.Messages) == 0
	c.Messages = append(c.Messages, Message{Who: "you", Text: text})
	c.Thinking, c.Partial = true, ""
	b.mu.Unlock()
	msg := text
	if first {
		msg = b.context(c) + "\n\nThe owner says:\n" + text
	}
	go func() {
		if err := b.ask(c, msg); err != nil {
			b.mu.Lock()
			c.Messages = append(c.Messages, Message{Who: "error", Text: err.Error()})
			c.Thinking = false
			b.mu.Unlock()
		}
	}()
	return nil
}

func (b *Builder) busyLocked() bool {
	if b.idle == nil {
		return false
	}
	select {
	case <-b.idle:
		return false
	default:
		return true
	}
}

// context is what the builder is told at the start of a dialog.
func (b *Builder) context(c *Chat) string {
	if c.Kind == "factory" {
		return "This is the New factory dialog. Use the new-factory skill. The owner wants a factory: a standing team that works on one project folder."
	}
	f := b.opt.Hub.Factory(c.Factory)
	var s strings.Builder
	fmt.Fprintf(&s, "This is the Add member dialog for the factory %q (id %s), working in %s. Use the new-member skill.\n\nIts members now:\n", f.Name, f.ID, f.Project)
	def := f.Def()
	for _, m := range f.MemberNames() {
		w := def.Workers[m]
		job := ""
		if w != nil {
			job = firstLine(w.Prompt)
		}
		fmt.Fprintf(&s, "- %s (%s): %s\n", m, roleOf(def, m), job)
	}
	if def.Blueprint != nil && def.Blueprint.Root != nil {
		s.WriteString("\nIts blueprint, in order:\n")
		for _, st := range def.Blueprint.Root.Stages {
			fmt.Fprintf(&s, "- stage %s, worked by %s\n", st.Name, st.Worker)
		}
	}
	return s.String()
}

// ask runs one turn of the builder for a dialog and waits for it to end.
func (b *Builder) ask(c *Chat, text string) error {
	if err := b.ensure(c.ID); err != nil {
		return err
	}
	b.mu.Lock()
	p := b.proc
	b.idle = make(chan struct{})
	idle := b.idle
	b.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	_, err := p.Call(ctx, map[string]any{"type": "prompt", "message": text})
	cancel()
	if err != nil {
		b.settle()
		return fmt.Errorf("The builder could not be asked: %v", err)
	}
	select {
	case <-idle:
	case <-p.Done():
		b.settle()
		return errors.New("The builder's Pi stopped. Send your message again.")
	case <-time.After(10 * time.Minute):
		p.Call(context.Background(), map[string]any{"type": "abort"})
		b.settle()
		return errors.New("The builder took more than ten minutes and was stopped.")
	}
	return nil
}

func (b *Builder) settle() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.idle != nil && b.busyLocked() {
		close(b.idle)
	}
	if c := b.chat[b.on]; c != nil {
		if c.Partial != "" {
			c.Messages = append(c.Messages, Message{Who: "builder", Text: c.Partial})
			c.Partial = ""
		}
		c.Thinking = false
	}
}

// ensure has the builder's Pi running in the dialog's own session.
func (b *Builder) ensure(chat string) error {
	b.mu.Lock()
	if b.proc != nil && b.on == chat {
		select {
		case <-b.proc.Done():
		default:
			b.mu.Unlock()
			return nil
		}
	}
	old := b.proc
	b.proc, b.on = nil, chat
	b.mu.Unlock()
	if old != nil {
		old.Stop(5 * time.Second)
	}
	run := filepath.Join(b.dir, "run")
	if err := store.WriteFile(filepath.Join(run, "builder-tools.ts"), toolsExtension); err != nil {
		return err
	}
	if err := store.WriteFile(filepath.Join(run, "prompt.md"), []byte(systemPrompt)); err != nil {
		return err
	}
	args := []string{"--agent-dir", b.opt.Hub.AgentDir(), "--session-dir", filepath.Join(b.dir, "sessions"), "--session-id", "builder-" + chat,
		// --tools is an allowlist that covers extension tools too, so the
		// builder's own tools are named with the read-only built-in ones.
		"--tools", "read,grep,find,ls," + strings.Join(Tools, ","), "--no-skills", "-e", filepath.Join(run, "builder-tools.ts"),
		"--append-system-prompt", filepath.Join(run, "prompt.md")}
	skills, _ := fs.ReadDir(skillsFS, "skills")
	for _, s := range skills {
		data, err := fs.ReadFile(skillsFS, "skills/"+s.Name()+"/SKILL.md")
		if err != nil {
			continue
		}
		p := filepath.Join(run, "skills", s.Name(), "SKILL.md")
		if err := store.WriteFile(p, data); err != nil {
			return err
		}
		args = append(args, "--skill", filepath.Dir(p))
	}
	if m := b.opt.Hub.DefaultModel(); m != "" {
		args = append(args, "--model", m)
	}
	home, _ := os.UserHomeDir()
	if home == "" {
		home = b.dir
	}
	errs, _ := os.OpenFile(filepath.Join(run, "pi.stderr"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	p, err := pirun.Start(pirun.Config{Args: args, Dir: home, Stderr: errs,
		Env: []string{"RIGROLL_URL=" + b.opt.URL, "RIGROLL_TOKEN=" + b.opt.Token, "RIGROLL_CHAT=" + chat, "PI_AUTO_HANDOVER_ENABLED=0"}},
		func(e pirun.Event) { b.onEvent(chat, e) })
	if err != nil {
		return fmt.Errorf("The builder's Pi could not start: %v", err)
	}
	b.mu.Lock()
	b.proc = p
	b.mu.Unlock()
	return nil
}

func (b *Builder) onEvent(chat string, e pirun.Event) {
	b.mu.Lock()
	c := b.chat[chat]
	b.mu.Unlock()
	if c == nil {
		return
	}
	switch e.Type {
	case "message_update":
		var u struct {
			E struct{ Type, Delta string } `json:"assistantMessageEvent"`
		}
		e.Decode(&u)
		if u.E.Type == "text_delta" {
			b.mu.Lock()
			c.Partial += u.E.Delta
			b.mu.Unlock()
		}
	case "message_end":
		var msg struct {
			Message struct {
				Role         string
				Content      json.RawMessage
				StopReason   string `json:"stopReason"`
				ErrorMessage string `json:"errorMessage"`
			}
		}
		e.Decode(&msg)
		if msg.Message.Role != "assistant" {
			return
		}
		var parts []struct{ Type, Text string }
		json.Unmarshal(msg.Message.Content, &parts)
		var said []string
		for _, p := range parts {
			if p.Type == "text" && strings.TrimSpace(p.Text) != "" {
				said = append(said, strings.TrimSpace(p.Text))
			}
		}
		b.mu.Lock()
		c.Partial = ""
		if t := strings.Join(said, "\n\n"); t != "" {
			c.Messages = append(c.Messages, Message{Who: "builder", Text: t})
		}
		if msg.Message.StopReason == "error" {
			c.Messages = append(c.Messages, Message{Who: "error", Text: "The model call failed: " + msg.Message.ErrorMessage})
		}
		b.mu.Unlock()
	case "agent_settled":
		b.settle()
	}
}

// Close stops the builder's Pi.
func (b *Builder) Close() {
	b.mu.Lock()
	p := b.proc
	b.proc = nil
	b.mu.Unlock()
	if p != nil {
		p.Stop(5 * time.Second)
	}
}

func firstLine(prompt string) string {
	for _, l := range strings.Split(prompt, "\n") {
		l = strings.TrimSpace(l)
		if l != "" && !strings.HasPrefix(l, "#") {
			if len(l) > 160 {
				l = l[:160] + "…"
			}
			return l
		}
	}
	return ""
}
