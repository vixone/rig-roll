package factory

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rigroll/internal/pirun/pitest"
)

var phonePics = [][]byte{[]byte("\x89PNG\r\n\x1a\nfirst"), []byte("\xff\xd8\xffsecond")}

// listed are the files a message with attachments names.
func listed(t *testing.T, text string) []string {
	t.Helper()
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(l, "- [image-") {
			_, path, _ := strings.Cut(l, "] ")
			out = append(out, strings.TrimSuffix(path, " (shown to you as an image)"))
		}
	}
	return out
}

func phoneSaid(t *testing.T, f *Factory) string {
	t.Helper()
	var got []Event
	for _, e := range f.Since(0) {
		if e.Kind == "you" && e.Via == "phone" {
			got = append(got, e)
		}
	}
	if len(got) != 1 {
		t.Fatalf("the page's lines: %+v", got)
	}
	return got[0].Text
}

func kept(t *testing.T, files []string) {
	t.Helper()
	if len(files) != len(phonePics) {
		t.Fatalf("files: %q", files)
	}
	for i, p := range files {
		got, err := os.ReadFile(p)
		if err != nil || string(got) != string(phonePics[i]) {
			t.Fatalf("%s holds %q, %v", p, got, err)
		}
	}
	if filepath.Ext(files[0]) != ".png" || filepath.Ext(files[1]) != ".jpg" {
		t.Fatalf("names: %q", files)
	}
}

func TestPicturesFromThePhoneReachTheLeadOnce(t *testing.T) {
	log := pitest.Use(t, pitest.Rule{Match: "look here", Reply: "I see."})
	dir := project(t, linear, "lead:foreman", "analyst:spec", "builder:implement")
	f := open(t, dir)
	waits, blind, err := f.SayOutsidePictures("look here", "7:1:1", phonePics)
	if err != nil || waits || blind {
		t.Fatalf("say: waits %v, blind %v, %v", waits, blind, err)
	}
	replies(t, f, 1)
	said := phoneSaid(t, f)
	if !strings.HasPrefix(said, "look here\n\n[image-1] [image-2]\n\nThe owner attached:") {
		t.Fatalf("said: %q", said)
	}
	kept(t, listed(t, said))
	b, _ := os.ReadFile(log)
	for _, p := range phonePics {
		if !strings.Contains(string(b), `"data":"`+base64.StdEncoding.EncodeToString(p)+`"`) {
			t.Fatalf("the Lead did not get the picture %q as an image", p)
		}
	}

	// Handed in again, after a restart too: one turn, and no new files.
	f.Close()
	f = open(t, dir)
	if _, _, err := f.SayOutsidePictures("look here", "7:1:1", phonePics); err != nil {
		t.Fatal(err)
	}
	if n := sentWith(t, log, "look here"); n != 1 {
		t.Fatalf("the Lead was given it %d times", n)
	}
	if up, _ := os.ReadDir(filepath.Join(f.dir, "uploads")); len(up) != 2 {
		t.Fatalf("%d uploads", len(up))
	}

	// A picture with no words goes too.
	if _, _, err := f.SayOutsidePictures("", "7:1:2", phonePics[:1]); err != nil {
		t.Fatal(err)
	}
	replies(t, f, 2)
}

func TestPicturesFromThePhoneWaitForTheLeadAcrossARestart(t *testing.T) {
	log := pitest.Use(t)
	dir := project(t, linear, "lead:foreman", "analyst:spec", "builder:implement")
	f := heldOpen(t, dir)
	if _, _, err := f.SayOutsidePictures("later", "7:1:1", phonePics); err != nil {
		t.Fatal(err)
	}
	f.Close()
	holdEngine = false
	f = open(t, dir)
	replies(t, f, 1)
	b, _ := os.ReadFile(log)
	if !strings.Contains(string(b), base64.StdEncoding.EncodeToString(phonePics[0])) {
		t.Fatal("the picture was lost with the restart")
	}
}

func TestALeadThatTakesNoImagesGetsThePath(t *testing.T) {
	log := pitest.Use(t)
	f := heldOpen(t, project(t, linear, "lead:foreman", "analyst:spec", "builder:implement"))
	f.mu.Lock()
	lead := f.member(f.def.Foreman)
	f.mu.Unlock()
	if err := lead.ensure(); err != nil {
		t.Fatal(err)
	}
	lead.mu.Lock()
	lead.images = false
	lead.mu.Unlock()
	_, blind, err := f.SayOutsidePictures("see?", "7:1:1", phonePics)
	if err != nil || !blind {
		t.Fatalf("blind %v, %v", blind, err)
	}
	kept(t, listed(t, phoneSaid(t, f)))
	_, blind, err = f.NewOutsidePictureTask("Fix this", "7:1:2", phonePics)
	if err != nil || !blind {
		t.Fatalf("a task: blind %v, %v", blind, err)
	}
	if b, _ := os.ReadFile(log); strings.Contains(string(b), base64.StdEncoding.EncodeToString(phonePics[0])) {
		t.Fatal("an image went to a model that takes none")
	}
}

func TestATaskFromThePhoneKeepsItsPictures(t *testing.T) {
	f, dir := held(t, linear, "analyst:spec", "builder:implement")
	id, blind, err := f.NewOutsidePictureTask("Fix this", "7:1:1", phonePics)
	if err != nil || blind {
		t.Fatalf("blind %v, %v", blind, err)
	}
	it := item(t, f, id)
	if it.Title != "Fix this" || len(it.Run.Images) != 2 {
		t.Fatalf("the task: %+v %+v", it, it.Run)
	}
	// The member who works on it is told where the files are.
	kept(t, listed(t, it.Run.Request))
	kept(t, it.Run.Images)
	if said := phoneSaid(t, f); said != it.Run.Request {
		t.Fatalf("the page's line: %q", said)
	}
	f.Close()
	f = heldOpen(t, dir)
	if again, _, err := f.NewOutsidePictureTask("Fix this", "7:1:1", phonePics); err != nil || again != id {
		t.Fatalf("again: %s %v", again, err)
	}
	if up, _ := os.ReadDir(filepath.Join(f.dir, "uploads")); len(up) != 2 {
		t.Fatalf("%d uploads", len(up))
	}
}

func TestTheMemberWhoWorksOnAPhoneTaskIsToldTheFile(t *testing.T) {
	log := pitest.Use(t)
	f := open(t, project(t, linear, "lead:foreman", "analyst:spec", "builder:implement"))
	id, _, err := f.NewOutsidePictureTask("Fix this", "7:1:1", phonePics)
	if err != nil {
		t.Fatal(err)
	}
	file := item(t, f, id).Run.Images[0]
	waitFor(t, "the Analyst's brief to name the file", func() bool {
		b, _ := os.ReadFile(log)
		for _, l := range strings.Split(string(b), "\n") {
			session, command, _ := strings.Cut(l, " ")
			if strings.Contains(session, "analyst") && strings.Contains(command, `"type":"prompt"`) && strings.Contains(command, file) {
				return true
			}
		}
		return false
	})
	if _, err := os.ReadFile(file); err != nil {
		t.Fatal(err)
	}
}
