package web

// The Lead of the team a crew was made for (crewOf, hub.Crew) sets that crew
// up: team_read, team_pause, team_seat and team_settings take its name or id in
// team.

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"

	"rigroll/internal/factory"
)

// crewActions are what a Lead may do on its crew, each with what it says of
// itself there when that is less than in the Lead's own team.
var crewActions = map[string]string{
	"team.read":         "",
	"team.pause":        "",
	"team.resume":       "",
	"seat.set":          "change a member's settings: model, thinking, tools off, prompt sections",
	"seat.scale":        "",
	"seat.bounds":       "",
	"seat.remove":       "remove a seat that no stage names",
	"seat.remove_stage": "",
	"settings.set":      "change the crew's settings: check, team cap, how many tasks are started at once, Scaling",
	factory.ActMoney:    "",
	"settings.auto":     "",
	"settings.send_to":  "",
	"team.delete":       "remove the crew from rig-roll (its files stay)",
}

var errCrewOnly = errors.New("For a crew you can use only team_read, team_pause, team_seat (set: model, thinking, toolsOff, sections; scale; bounds; remove_stage), seat_remove and team_settings (set: check, teamCap, tasksAtOnce, scaling; money; auto; send_to; delete_team). Links for a crew are team_links, its id in from or to. Everything else, a skill from the internet too, is the owner's on the crew's page, or its Lead's. Leave team out to act on your own team. Nothing was changed.")

// ownSeatRemove is seat_remove with no crew named: the Lead's own team.
func ownSeatRemove(tool string, raw []byte) bool {
	var in struct{ Team string }
	return tool == "seat_remove" && json.Unmarshal(raw, &in) == nil && strings.TrimSpace(in.Team) == ""
}

// onCrew turns a call that names a crew in team to that crew; c.parent is
// then the caller's own team.
func (c *actCtx) onCrew(a *action) error {
	if strings.TrimSpace(c.a.Team) == "" || a.Name == "task.hand" { // hand names a linked team
		return nil
	}
	crew, err := c.s.Hub.Crew(c.f.ID, c.a.Team)
	if err != nil {
		return err
	}
	if _, ok := crewActions[a.Name]; !ok {
		return errCrewOnly
	}
	switch a.Name {
	case "seat.set":
		if c.a.DisplayName != nil || c.a.HandoverTokens != nil || c.a.WhenFull != nil {
			return errCrewOnly
		}
	case "settings.set":
		rest := c.a.ConfigPatch
		rest.Check, rest.TeamCap, rest.TasksAtOnce, rest.Scaling = nil, nil, nil, nil
		// The action itself says where these are changed.
		rest.SpendLimit, rest.SlowAtPercent, rest.PauseAtPercent, rest.Auto, rest.LeadFree = nil, nil, nil, nil, nil
		if !reflect.ValueOf(rest).IsZero() {
			return errCrewOnly
		}
	}
	c.parent, c.f = c.f, crew
	return nil
}

// crewAsks is what needs the owner's Yes on a crew, whatever he lets the Lead
// do in its own team: it reaches past the crew. The daily limit does not.
func crewAsks(a *action, in *actArgs) bool {
	switch a.Name {
	case "team.delete", "settings.send_to":
		return true
	case "settings.auto":
		return in.Auto != nil && !*in.Auto
	}
	return false
}

// crewHow is crewAsks for team_read's list of actions.
func crewHow(a *action) string {
	switch {
	case a.Name == "settings.auto":
		return "on: do now; off: asks the owner"
	case crewAsks(a, &actArgs{}):
		return "asks the owner"
	}
	return "do now"
}

// crewCard names the crew in the owner's question and in the call the card
// keeps, so that the Yes acts on the crew and on nothing else.
func (c *actCtx) crewCard(question, args string) (string, string, error) {
	var kept map[string]any
	if err := json.Unmarshal([]byte(args), &kept); err != nil {
		return "", "", err
	}
	kept["team"] = c.f.ID
	b, err := json.Marshal(kept)
	return "in the crew " + c.f.Summary().Name + ", " + question, string(b), err
}

// crewDid puts the change in the crew's activity, naming the Lead that did
// it, and gives the crew's Lead a note when it concerns its work.
func (c *actCtx) crewDid(a *action, did string) {
	lead := "The Lead of "
	if c.approved {
		lead = "On the owner's Yes, the Lead of "
	}
	lead += c.parent.Summary().Name + " "
	line := lead + did + ": " + strings.TrimRight(c.reason(), ".") + "."
	if a.Undo != "" {
		line += " To undo: " + a.Undo + "."
	}
	switch {
	case a.Name == "team.delete", a.Name == "team.pause", a.Name == "team.resume", a.Name == "seat.set" && c.a.ToolsOff == nil && len(c.a.Sections) == 0:
		c.f.LeadDid(line)
	default:
		c.f.TellLead(line)
	}
}
