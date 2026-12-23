package factory

import (
	"fmt"
	"path/filepath"

	"rigroll/internal/ofs"
	"rigroll/internal/store"
)

// ImportReportName is the file in the team's state folder that keeps the
// report of the import its definition came from.
const ImportReportName = "factory-import.json"

// SaveImportReport keeps the report of an import into project.
func SaveImportReport(project string, rep *ofs.ImportReport) error {
	return store.WriteJSON(filepath.Join(StateDir(project), ImportReportName), rep)
}

// importLeftOut is what the kept report says was left out. A team without a
// report has none; a report that cannot be read says so in its place, since
// a team can work without it.
func importLeftOut(dir string) []string {
	var rep ofs.ImportReport
	if _, err := store.ReadJSON(filepath.Join(dir, ImportReportName), &rep); err != nil {
		return []string{fmt.Sprintf("The import's report, %s, cannot be read: %v.", filepath.Join(dir, ImportReportName), err)}
	}
	return rep.Dropped
}
