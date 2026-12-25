package builder

// A proposal may hold a schedule: the task the new team opens by itself. It is
// checked when it is proposed and made with the team, on the owner's Yes.

import (
	"fmt"

	"rigroll/internal/factory"
	"rigroll/internal/hub"
)

// Schedule is a proposed schedule, with the words the card shows.
type Schedule struct {
	factory.Schedule
	Words string `json:"words"`
}

func checkSchedule(s *Schedule) error {
	if s == nil {
		return nil
	}
	words, err := factory.CheckSchedule(s.Schedule)
	if err != nil {
		return fmt.Errorf("The schedule does not work. Fix this and propose again: %v", err)
	}
	s.Words = words
	return nil
}

// SetZone keeps the time zone of the owner's browser for the schedule.
func (b *Builder) SetZone(chat, zone string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if c := b.chat[chat]; c != nil {
		c.zone = zone
	}
}

// addSchedule makes the proposed schedule of the team just made. The team
// stands either way, so a failure is a note.
func (b *Builder) addSchedule(c *Chat, out *hub.Created, s *Schedule) {
	f := b.opt.Hub.Factory(out.ID)
	if s == nil || f == nil {
		return
	}
	b.mu.Lock()
	zone := s.Zone
	if zone == "" {
		zone = c.zone
	}
	b.mu.Unlock()
	v, err := f.AddSchedule(factory.ScheduleChange{Text: &s.Text, Kind: &s.Kind, At: &s.At, Every: &s.Every, Cron: &s.Cron, Zone: &zone})
	if err != nil {
		out.Notes = append(out.Notes, fmt.Sprintf("The team was made, but its schedule was not: %v Add it in Settings, Schedules.", err))
		return
	}
	out.Notes = append(out.Notes, fmt.Sprintf("Schedule %s: %s (%s).", v.ID, s.Words, v.Zone))
}
