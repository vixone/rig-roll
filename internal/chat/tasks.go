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
	{"stats", "Your teams' figures: the last 7 days or today"},
	{"task", "Add a task: /task and what to do"},
	{"team", "Your teams, and pin one"},
	{"unpin", "Let the pinned team go"},
	{"help", "The commands"},
}

const commandList = `/status shows how your teams stand.
/stats shows each team's last 7 days; /stats and a team's number or name shows it in full. Add today for today only.
/task and what to do adds a task.
/team shows your teams; /team 2 or /team and a name pins one.
/unpin lets the pinned team go.
/help shows this list.

Anything else you write goes to the Lead of a team, and its answer comes back. With several teams, a message and a /task go to the first of these that fits: the team whose message you reply to, the team whose name it starts with ("shop: fix the login"), the pinned team, the team you have just been talking with. Without one, rig-roll asks which team.`

// commandWord is a command, with or without the bot's name after it. A path
// such as /tmp/x is not one.
var commandWord = regexp.MustCompile(`^/([A-Za-z0-9_]+)(?:@[A-Za-z0-9_]+)?$`)

// Standing is how a team stands, a line per task and card.
type Standing struct {
	Running, Waiting, Cards []string
	Spent, Limit            float64 // today's, in USD; no limit is 0
	Held                    bool
	// Paused is the pause's line, "" for none (pause.go).
	Paused string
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

// deliver does what a message from the phone asks. It gives what to answer,
// "" for nothing (the Lead answers later), and whether the team took it.
// pictures are those downloaded for it, left why others were not.
func (b *Bridge) deliver(p *message, pictures [][]byte, left []string) (string, bool) {
	teams := b.opt.Teams.ChatTeams()
	if p.Kind == "status" {
		return b.standing(teams, p.teamKey), false
	}
	if p.Kind == "stats" {
		return b.stats(teams, p.teamKey, p.Text), false
	}
	t, ok := find(teams, p.teamKey)
	// What a late reply to a card is told first, sent or not.
	settled := ""
	if p.Settled != "" {
		// On a line of its own: it may end without a full stop.
		settled = "That card was already settled, so nothing was changed.\n" + p.Settled + "\n"
	}
	if !ok {
		return settled + "Not sent: that team was removed.", false
	}
	// With several teams, every message is told which one got it.
	name, several, to := label(teams, t), len(teams) > 1 || p.Question != 0, ""
	if several {
		to = " to " + name
	}
	if len(p.Attached) > 0 && len(pictures) == 0 {
		return notSent(left), false
	}
	more := ""
	if len(left) > 0 {
		more = leftOut(left)
	}
	if p.Kind == "task" {
		var id string
		var blind bool
		var err error
		if len(pictures) > 0 {
			id, blind, err = b.opt.Teams.AddPictureTask(t.ID, p.Text, p.Ref, pictures)
		} else {
			id, err = b.opt.Teams.AddTask(t.ID, p.Text, p.Ref)
		}
		if err != nil {
			return "The task was not added" + to + ". " + err.Error(), false
		}
		if blind {
			more += " " + blindTask
		}
		return strings.TrimSpace(id + " is in line for " + name + ". " + more), true
	}
	var waits, blind bool
	var err error
	if len(pictures) > 0 {
		waits, blind, err = b.opt.Teams.SayPictures(t.ID, p.Text, p.Quote, p.Ref, pictures)
	} else {
		waits, err = b.opt.Teams.SayOutside(t.ID, p.Text, p.Quote, p.Ref)
	}
	switch {
	case err != nil && several:
		return settled + "Not sent" + to + ". " + err.Error(), false
	case err != nil:
		return settled + "The team could not take your message, so send it again later. " + err.Error(), false
	}
	said := ""
	switch {
	case settled != "" && several:
		said = settled + "Your words went to the Lead of " + name + "."
	case settled != "":
		said = settled + "Your words went to the Lead."
	case several:
		said = "Sent" + to + "."
	}
	if waits {
		said = strings.TrimSpace(said + " The Lead is busy. Your message is next in line.")
	}
	if blind {
		more += " " + blindLead
	}
	return strings.TrimSpace(said + " " + strings.TrimSpace(more)), true
}

// standing is the answer to /status: a line per team, then in full the one
// the message was for, if any.
func (b *Bridge) standing(teams []Team, chosen teamKey) string {
	if len(teams) == 0 {
		return teamList(teams, teamKey{}, teamKey{})
	}
	var lines []string
	full := "Reply to a team's message, or pin one with /team, to see it in full."
	for _, t := range teams {
		name := label(teams, t)
		_, this := find([]Team{t}, chosen)
		s, ok := b.opt.Teams.Standing(t.ID)
		if !ok {
			lines = append(lines, name+": cannot be opened. See rig-roll on your computer.")
			if this {
				full = ""
			}
			continue
		}
		lines = append(lines, fmt.Sprintf("%s: %s running, %s on you", name,
			count(len(s.Running), "task", "tasks"), count(len(s.Cards), "card waits", "cards wait")))
		if s.Paused != "" {
			lines[len(lines)-1] += ". " + s.Paused
		}
		if !this {
			continue
		}
		full = name
		if s.Held {
			full += " (held: nothing new starts)"
		}
		full += "\n" + list("Running", s.Running) + list("Waiting in line", s.Waiting) + list("Waiting on you", s.Cards)
		full += fmt.Sprintf("Spent today: $%.2f", s.Spent)
		if s.Limit > 0 {
			full += fmt.Sprintf(" of $%.2f", s.Limit)
		}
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
	teams := b.opt.Teams.ChatTeams()
	news := b.opt.Teams.News()
	b.collectFiles() // as for answers (collect)
	for _, n := range news {
		key := "news:" + n.Team + ":" + n.Item + ":" + n.Key
		b.mu.Lock()
		var err error
		if !slices.Contains(b.st.Took, key) {
			was := b.st
			if b.st.Phone != nil && (n.Send || b.st.Reports == "all" || b.st.Reports == "" && n.Phone) {
				from := teamKey{}
				if t, ok := find(teams, teamKey{Team: n.Team}); ok {
					from = keyOf(t)
				}
				b.put(from, newsText(n))
				if n.Item == "pause" && n.How == "paused" {
					b.buttons([]Button{{"Resume", resumeData + n.Team}})
				}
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
	if n.Item == "pause" {
		return n.TeamName + ": " + n.Report
	}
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
