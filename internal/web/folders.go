package web

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"rigroll/internal/hub"
	"rigroll/internal/worktree"
)

// The Project folder line of the New factory window: whether the path in it
// is there, and the folders to browse. Folder names only, never files.

// DockerProjects is where the Docker image keeps the owner's projects.
const DockerProjects = "/projects"

// projectsDir is DockerProjects, or a test's folder.
var projectsDir = DockerProjects

type folderList struct {
	State   string   `json:"state"` // empty | exists | new | bad
	Path    string   `json:"path,omitempty"`
	Error   string   `json:"error,omitempty"`
	At      string   `json:"at,omitempty"`     // the folder shown by Browse
	Parent  string   `json:"parent,omitempty"` // "" at the top
	Folders []string `json:"folders,omitempty"`
	NoGit   bool     `json:"noGit,omitempty"` // a folder that is there, without git
	// Team is the team that works in the folder already, and NoCopy why a new
	// one cannot work on a copy of it, "" when it can.
	Team   string `json:"team,omitempty"`
	NoCopy string `json:"noCopy,omitempty"`
	// Send says this rig-roll knows "Send merged work to": a laptop's page
	// asks a server before it makes a team there.
	Send bool `json:"send,omitempty"`
}

// folders is a POST, so that the Origin check holds for it too.
func (s *Server) folders(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path   string
		Browse bool
		Git    string // a git address in place of a folder: where it goes
	}
	if !read(w, r, &in) {
		return
	}
	out := folderList{State: "empty"}
	if strings.TrimSpace(in.Git) != "" {
		out.Send = true
		if _, dir, err := s.Hub.CloneTarget(in.Git); err != nil {
			out.State, out.Error = "bad", err.Error()
		} else {
			out.State, out.Path = "new", dir
		}
	} else if strings.TrimSpace(in.Path) != "" {
		dir, isNew, err := s.Hub.Folder(in.Path)
		switch {
		case err != nil:
			out.State, out.Error = "bad", err.Error()
		case isNew:
			out.State, out.Path = "new", dir
		default:
			out.State, out.Path = "exists", dir
			if !in.Browse {
				out.NoGit = !worktree.IsRepo(dir)
				out.Team, out.NoCopy = s.Hub.TeamOn(dir)
			}
		}
	}
	if in.Browse {
		out.At = out.Path
		if out.State != "exists" {
			out.At = s.browseStart()
			// A folder refused only for not being kept can still be looked into,
			// on the way to a kept one; the line says why, not the list.
			if dir, isNew, err := hub.Folder(in.Path); err == nil {
				out.Error = ""
				if !isNew {
					out.At = dir
				}
			}
		}
		if up := filepath.Dir(out.At); up != out.At {
			out.Parent = up
		}
		var err error
		if out.Folders, err = folderNames(out.At); err != nil {
			out.Error = "rig-roll cannot read this folder."
		}
	}
	reply(w, 200, out)
}

// browseStart is where Browse begins when the line names no folder there is.
func (s *Server) browseStart() string {
	if st, err := os.Stat(projectsDir); s.Container && err == nil && st.IsDir() {
		return projectsDir
	}
	if home, err := os.UserHomeDir(); err == nil {
		return home
	}
	return string(filepath.Separator)
}

// folderNames are the folders in dir, links to folders included and hidden
// ones left out.
func folderNames(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	var names []string
	for _, e := range entries {
		n := e.Name()
		if strings.HasPrefix(n, ".") {
			continue
		}
		isDir := e.IsDir()
		if e.Type()&fs.ModeSymlink != 0 {
			st, err := os.Stat(filepath.Join(dir, n))
			isDir = err == nil && st.IsDir()
		}
		if isDir {
			names = append(names, n)
		}
	}
	return names, err
}
