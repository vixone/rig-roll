package web

import (
	"path/filepath"

	"rigroll/internal/sshlink"
	"rigroll/internal/store"
)

// SavedServer is a server of the list in home, for the command line, which
// reads the list itself and changes it only through the running server.
type SavedServer struct {
	ID, Name, Pin string
	SSH           *sshlink.Dest // nil for one connected by its address
}

// SavedServers reads the list of the rig-roll whose home folder is home.
func SavedServers(home string) ([]SavedServer, error) {
	var f serversFile
	if _, err := store.ReadJSON(filepath.Join(home, "servers.json"), &f); err != nil {
		return nil, err
	}
	var out []SavedServer
	for _, e := range f.Servers {
		out = append(out, SavedServer{ID: e.ID, Name: e.Name, Pin: e.Pin, SSH: e.SSH})
	}
	return out, nil
}
