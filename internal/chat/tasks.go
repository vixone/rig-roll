package chat

// The phone's commands for tasks (docs/design.md 8.11): how the teams stand,
// a new task, and the ends of tasks that are sent to the phone. rig-roll
// answers all of it itself, without a turn of any member.

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Command is one line of the bot's menu.
type Command struct{ Name, About string }

var commands = []Command{
	{"status", "How your teams stand"},
	{"task", "Add a task: /task and what to do"},
	{"team", "Your teams, and switch between them"},
	{"help", "The commands"},
}

const commandList = `/status shows how your teams stand.
/task and what to do adds a task for the team you are talking to.
/team shows your teams; /team 2 switches to the second.
/help shows this list.

Anything else you write goes to the Lead of your team, and its answer comes back.`

// commandWord is a command, with or without the bot's name after it. A path
// such as /tmp/x is not one.
var commandWord = regexp.MustCompile(`^/([A-Za-z0-9_]+)(?:@[A-Za-z0-9_]+)?$`)

// Standing is how a team stands, a line per task and card.
type Standing struct {
	Running, Waiting, Cards []string
	Spent, Limit            float64 // today's, in USD; no limit is 0
	Held                    bool
}

// News is a task that ended, or a scheduled one that waits on the owner.
type News struct {
	Team, TeamName string
	Item, Key      string // Key tells two pieces of news of one task apart
	Card           string // the card it waits on, "" for an end
	Task           string // the number and the title
	// Schedule is the schedule that opened the task and When its times,
	// Send its switch "Send me the result". Phone says the owner made the
	// task from the phone.
	Schedule, When string
	Send, Phone    bool
	How            string // done, done (not merged), closed, failed, stopped or waiting
	Report, Result string
}

// setMenu sets the bot's menu and gives the token it is set for, "" to try
// again with the next read.
func (b *Bridge) setMenu(ctx context.Context, token string) string {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := b.opt.Service.SetCommands(ctx, token, commands); err != nil {
		return ""
	}
	return token
}

// Paired says whether a phone is paired.
func (b *Bridge) Paired() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.st.Phone != nil
}

// SetReports says whose ends are sent to the phone: phone, all or none.
func (b *Bridge) SetReports(which string) error {
	switch which {
	case "phone":
		which = ""
	case "all", "none":
	default:
		return errors.New("Choose phone, all or none.")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	was := b.st.Reports
	b.st.Reports = which
	if err := b.save(); err != nil {
		b.st.Reports = was
		return err
	}
	b.opt.Teams.Changed()
	return nil
}

// deliver does what a message from the phone asks and gives what to answer,
// "" for nothing: the Lead answers later.
func (b *Bridge) deliver(p *message) string {
	switch p.Kind {
	case "status":
		return b.standing(p.Team)
	case "task":
		id, err := b.opt.Teams.AddTask(p.Team, p.Text, p.Ref)
		if err != nil {
			return "The task was not added. " + err.Error()
		}
		t, _ := chosen(b.opt.Teams.ChatTeams(), p.Team)
		return id + " is in line for " + t.Name + "."
	}
	waits, err := b.opt.Teams.SayOutside(p.Team, p.Text, p.Ref)
	switch {
	case err != nil:
		return "The team could not take your message, so send it again later. " + err.Error()
	case waits:
		return "The Lead is busy. Your message is next in line."
	}
	return ""
}

// standing is the answer to /status: a line per team, then the chosen one.
func (b *Bridge) standing(chosenID string) string {
	teams := b.opt.Teams.ChatTeams()
	if len(teams) == 0 {
		return teamList(teams, "")
	}
	var lines []string
	full := ""
	for _, t := range teams {
		s, ok := b.opt.Teams.Standing(t.ID)
		if !ok {
			lines = append(lines, t.Name+": cannot be opened. See rig-roll on your computer.")
			continue
		}
		lines = append(lines, fmt.Sprintf("%s: %s running, %s on you", t.Name,
			count(len(s.Running), "task", "tasks"), count(len(s.Cards), "card waits", "cards wait")))
		if t.ID != chosenID {
			continue
		}
		full = t.Name
		if s.Held {
			full += " (held: nothing new starts)"
		}
		full += "\n" + list("Running", s.Running) + list("Waiting in line", s.Waiting) + list("Waiting on you", s.Cards)
		full += fmt.Sprintf("Spent today: $%.2f", s.Spent)
		if s.Limit > 0 {
			full += fmt.Sprintf(" of $%.2f", s.Limit)
		}
	}
	if chosenID == "" {
		full = "Choose a team with /team to see it in full."
	}
	return strings.TrimSpace(strings.Join(lines, "\n") + "\n\n" + full)
}

func count(n int, one, more string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, more)
}

// listed is the most lines of one list on the phone.
const listed = 10

func list(head string, lines []string) string {
	if len(lines) == 0 {
		return head + ": nothing\n"
	}
	s := head + ":\n"
	for i, l := range lines {
		if i == listed {
			return s + fmt.Sprintf("- and %d more\n", len(lines)-listed)
		}
		s += "- " + l + "\n"
	}
	return s
}

// collectNews moves the news into the pieces that wait to be sent, as the
// settings say. Without a paired phone it is dropped, so that pairing one
// does not bring everything that ever ended.
func (b *Bridge) collectNews() {
	for _, n := range b.opt.Teams.News() {
		key := "news:" + n.Team + ":" + n.Item + ":" + n.Key
		b.mu.Lock()
		var err error
		if !slices.Contains(b.st.Took, key) {
			was := b.st
			if b.st.Phone != nil && (n.Send || b.st.Reports == "all" || b.st.Reports == "" && n.Phone) {
				b.st.Out = append(b.st.Out, split(newsText(n), b.opt.Service.Longest())...)
			}
			b.st.Took = append(b.st.Took, key)
			if i := len(b.st.Took) - keptRefs; i > 0 {
				b.st.Took = b.st.Took[i:]
			}
			if err = b.save(); err != nil {
				b.st = was
				b.opt.Log("chat.json could not be saved: " + err.Error())
			}
		}
		b.mu.Unlock()
		if err == nil {
			b.opt.Teams.NewsSent(n.Team, n.Item, n.Card)
		}
	}
}

var howWords = map[string]string{
	"done":              "Done.",
	"done (not merged)": "Done, and not merged.",
	"closed":            "It was closed without a result.",
	"failed":            "The run failed.",
	"stopped":           "It was stopped before it finished.",
	"waiting":           "It waits for you.",
}

// newsText is the message of a piece of news: the whole result for a schedule
// that sends it, else the short report.
func newsText(n News) string {
	if !n.Send {
		return strings.TrimSpace(n.TeamName + ": " + n.Task + "\n" + howWords[n.How] + "\n\n" + n.Report)
	}
	head := n.TeamName + ", schedule " + n.Schedule + " (" + n.When + ")\n" + n.Task
	if n.How != "done" {
		head += "\n" + howWords[n.How]
	}
	body := n.Result
	if strings.TrimSpace(body) == "" {
		body = n.Report
	}
	return strings.TrimSpace(head + "\n\n" + body)
}
