package web

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"rigroll/internal/factory"
)

// patchTeam changes the team's settings. A new name goes into registry.json
// too; when that cannot be written, the team keeps its old name and the
// answer says what was saved.
func (s *Server) patchTeam(f *factory.Factory, p factory.ConfigPatch) error {
	old := f.Summary().Name
	if err := f.PatchConfig(p); err != nil || p.Name == nil {
		return err
	}
	err := s.Hub.Rename(f.ID, strings.TrimSpace(*p.Name))
	if err == nil {
		return nil
	}
	say := fmt.Sprintf("The new name was not saved: registry.json could not be written (%v). The team is still called %s.", err, old)
	if err := f.PatchConfig(factory.ConfigPatch{Name: &old}); err != nil {
		say += " " + err.Error()
	}
	p.Name, p.ByLead = nil, false
	if !reflect.DeepEqual(p, factory.ConfigPatch{}) {
		say += " The other settings in this change were saved."
	}
	return errors.New(say)
}

// logUnsaved puts a write rig-roll makes by itself into the server's log when
// it fails.
func logUnsaved(what string, err error) {
	if err != nil {
		fmt.Println(time.Now().Format(time.RFC3339), "rig-roll could not save "+what+":", err)
	}
}
