package chat_test

import (
	"slices"
	"testing"

	"rigroll/internal/chat"
	"rigroll/internal/chat/telegram/standin"
)

func (s *hubStub) ResumeTeam(team string) (string, error) {
	s.mu.Lock()
	s.resumed = append(s.resumed, team)
	s.mu.Unlock()
	return team + " goes on.", nil
}

func (s *hubStub) resumes() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.resumed)
}

func TestAPausedTeamSaysSoOnThePhoneWithResume(t *testing.T) {
	const line = "Work is paused since Dec 26 14:00 by you."
	r := newRig(t, "Alpha", "Beta")
	r.hub.stands = map[string]chat.Standing{"alpha": {}, "beta": {Paused: line}}
	r.pair()

	// /status says it on the team's line, with Resume under the message.
	has(t, r.say("/status"), "Beta: 0 tasks running, 0 cards wait on you. "+line)
	sent := r.tg.Sent()
	status := sent[len(sent)-1]
	if !slices.Equal(status.Labels, []string{"Resume Beta"}) {
		t.Fatalf("buttons: %q", status.Labels)
	}
	r.tg.Press(standin.From{}, status.ID, status.Buttons[0])
	has(t, r.sent(len(sent) + 1)[len(sent)], "beta goes on.")
	if got := r.hub.resumes(); !slices.Equal(got, []string{"beta"}) {
		t.Fatalf("resumed %q", got)
	}

	// The notice that a pause began carries Resume, the one that it ended
	// does not.
	n := len(r.tg.Sent())
	r.hub.tell(chat.News{Team: "beta", TeamName: "Beta", Item: "pause", Key: "1", How: "paused", Phone: true, Report: line + " New tasks wait."})
	if got := r.sent(n + 1)[n]; got != "Beta: "+line+" New tasks wait." {
		t.Fatalf("notice: %q", got)
	}
	notice := r.tg.Sent()[n]
	if !slices.Equal(notice.Labels, []string{"Resume"}) {
		t.Fatalf("buttons: %q", notice.Labels)
	}
	r.hub.tell(chat.News{Team: "beta", TeamName: "Beta", Item: "pause", Key: "over:1", How: "resumed", Phone: true, Report: "Work goes on."})
	if got := r.sent(n + 2)[n+1]; got != "Beta: Work goes on." {
		t.Fatalf("notice: %q", got)
	}
	if b := r.tg.Sent()[n+1].Buttons; len(b) != 0 {
		t.Fatalf("buttons: %q", b)
	}
	if len(r.hub.got()) != 0 {
		t.Fatalf("the Lead got %q", r.hub.got())
	}
}
