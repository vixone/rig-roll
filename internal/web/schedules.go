package web

// Schedules: the page's routes and the Lead's tool for the tasks a team
// opens by itself (factory/schedules.go).

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"rigroll/internal/factory"
)

func (s *Server) scheduleRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/f/{id}/schedules", s.schedules)
	m.HandleFunc("POST /api/f/{id}/schedules", s.addSchedule)
	m.HandleFunc("PATCH /api/f/{id}/schedules/{sid}", s.changeSchedule)
	m.HandleFunc("DELETE /api/f/{id}/schedules/{sid}", s.removeSchedule)
	m.HandleFunc("POST /api/f/{id}/schedules/{sid}/run", s.runSchedule)
}

func (s *Server) schedules(w http.ResponseWriter, r *http.Request) {
	if f := s.fac(w, r); f != nil {
		reply(w, 200, map[string]any{"schedules": f.Schedules(), "paired": s.paired()})
	}
}

func (s *Server) addSchedule(w http.ResponseWriter, r *http.Request) {
	f := s.fac(w, r)
	var in factory.ScheduleChange
	if f == nil || !read(w, r, &in) {
		return
	}
	if err := s.maySend(in.Send); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	v, err := f.AddSchedule(in)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, 200, v)
}

func (s *Server) changeSchedule(w http.ResponseWriter, r *http.Request) {
	f := s.fac(w, r)
	var in factory.ScheduleChange
	if f == nil || !read(w, r, &in) {
		return
	}
	if err := s.maySend(in.Send); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	v, err := f.ChangeSchedule(r.PathValue("sid"), in)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, 200, v)
}

func (s *Server) removeSchedule(w http.ResponseWriter, r *http.Request) {
	f := s.fac(w, r)
	if f == nil {
		return
	}
	if err := f.RemoveSchedule(r.PathValue("sid")); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	reply(w, 200, map[string]string{})
}

func (s *Server) runSchedule(w http.ResponseWriter, r *http.Request) {
	f := s.fac(w, r)
	if f == nil {
		return
	}
	id, err := f.RunSchedule(r.PathValue("sid"))
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	reply(w, 200, map[string]string{"item": id})
}

// paired says whether this rig-roll has a phone to send a result to.
func (s *Server) paired() bool { return s.Chat != nil && s.Chat.Paired() }

// maySend refuses "Send me the result" without a phone.
func (s *Server) maySend(send *bool) error {
	if send != nil && *send && !s.paired() {
		return errors.New("Pair your phone first: All factories, Phone.")
	}
	return nil
}

// scheduleLine is one schedule as the Lead reads it.
func scheduleLine(v factory.ScheduleView) string {
	on := "on"
	if !v.Enabled {
		on = "off"
	}
	zone, err := time.LoadLocation(v.Zone)
	if err != nil {
		zone = time.UTC
	}
	line := fmt.Sprintf("%s (%s): %s, %s", v.ID, on, v.When, v.Zone)
	if t, err := time.Parse(time.RFC3339, v.Next); err == nil {
		line += ", next " + t.In(zone).Format("Mon 2 Jan 15:04")
	}
	if r := v.Run; r != nil {
		line += fmt.Sprintf("; last %s %s, %s", r.Task, r.How, factory.Dollars(r.Cost))
	}
	if v.Send {
		line += "; its result goes to the owner's phone"
	}
	if v.Note != "" {
		line += ". " + strings.TrimSuffix(v.Note, ".")
	}
	return line + ". Task: " + v.Text
}

// scheduleChange is what the Lead's call changes: an empty field stays.
func scheduleChange(a *actArgs) factory.ScheduleChange {
	given := func(v string) *string {
		if strings.TrimSpace(v) == "" {
			return nil
		}
		return &v
	}
	return factory.ScheduleChange{Text: given(a.Text), Kind: given(a.Kind), At: given(a.At), Every: a.Every, Pause: a.Pause,
		Cron: given(a.Cron), Zone: given(a.Zone), Enabled: a.Enabled, Send: a.Send}
}

func scheduleDone(v factory.ScheduleView, err error) (string, error) {
	if err != nil {
		return "", err
	}
	return scheduleLine(v), nil
}

var scheduleActions = []*action{
	{Name: "schedule.list", Tool: "team_schedule", Verb: "list", Read: true, Say: "list the schedules",
		run: func(c *actCtx) (string, error) {
			var out []string
			for _, v := range c.f.Schedules() {
				out = append(out, scheduleLine(v))
			}
			if out == nil {
				return "This team has no schedule.", nil
			}
			return strings.Join(out, "\n"), nil
		}},
	{Name: "schedule.add", Tool: "team_schedule", Verb: "add", Route: "POST /api/f/{id}/schedules", Say: "add a schedule: a task that opens by itself",
		run: func(c *actCtx) (string, error) {
			if err := c.s.maySend(c.a.Send); err != nil {
				return "", err
			}
			return scheduleDone(c.f.AddSchedule(scheduleChange(c.a)))
		},
		did: func(c *actCtx) string { return "added a schedule" }},
	{Name: "schedule.change", Tool: "team_schedule", Verb: "change", Route: "PATCH /api/f/{id}/schedules/{sid}", Say: "change a schedule's task or time",
		run: func(c *actCtx) (string, error) {
			if err := c.s.maySend(c.a.Send); err != nil {
				return "", err
			}
			return scheduleDone(c.f.ChangeSchedule(c.a.ID, scheduleChange(c.a)))
		},
		did: func(c *actCtx) string { return "changed the schedule " + c.a.ID }},
	{Name: "schedule.switch", Tool: "team_schedule", Verb: "switch", Route: "PATCH /api/f/{id}/schedules/{sid}", Say: "switch a schedule, or its \"Send me the result\", on or off",
		run: func(c *actCtx) (string, error) {
			if c.a.Enabled == nil && c.a.Send == nil {
				return "", fmt.Errorf("Say enabled or send, true or false.")
			}
			if err := c.s.maySend(c.a.Send); err != nil {
				return "", err
			}
			return scheduleDone(c.f.ChangeSchedule(c.a.ID, factory.ScheduleChange{Enabled: c.a.Enabled, Send: c.a.Send}))
		},
		did: func(c *actCtx) string {
			word := map[bool]string{true: "on", false: "off"}
			var said []string
			if c.a.Enabled != nil {
				said = append(said, "switched "+word[*c.a.Enabled]+" the schedule "+c.a.ID)
			}
			if c.a.Send != nil {
				said = append(said, "switched "+word[*c.a.Send]+" sending the result of "+c.a.ID)
			}
			return strings.Join(said, " and ")
		}},
	{Name: "schedule.remove", Tool: "team_schedule", Verb: "remove", Route: "DELETE /api/f/{id}/schedules/{sid}", Say: "remove a schedule",
		run: func(c *actCtx) (string, error) {
			if err := c.f.RemoveSchedule(c.a.ID); err != nil {
				return "", err
			}
			return "Removed " + c.a.ID + ". Its tasks stay.", nil
		},
		did: func(c *actCtx) string { return "removed the schedule " + c.a.ID }},
	{Name: "schedule.run", Tool: "team_schedule", Verb: "run", Route: "POST /api/f/{id}/schedules/{sid}/run", Say: "run a schedule now",
		run: func(c *actCtx) (string, error) {
			task, err := c.f.RunSchedule(c.a.ID)
			if err != nil {
				return "", err
			}
			return "Opened " + task + ".", nil
		},
		did: func(c *actCtx) string { return "ran the schedule " + c.a.ID + " now" }},
}
