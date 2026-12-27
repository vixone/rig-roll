package web

import (
	"net/http"

	"rigroll/internal/factory"
)

// olderShown is how many archived tasks the page lists at once.
const olderShown = 200

// archived is "Show older" under Done: the tasks in the archive, the last
// one done first, that hold every one of the words (factory/archive.go).
func (s *Server) archived(w http.ResponseWriter, r *http.Request, f *factory.Factory) {
	items, total := f.Older(r.URL.Query().Get("words"), olderShown)
	reply(w, 200, map[string]any{"items": items, "total": total})
}
