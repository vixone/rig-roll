package factory

// The files the Lead shows the owner also go to his phone (docs/design.md
// 8.11). They wait in state.json until the bridge (internal/chat) has taken
// them over.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
)

// PhoneFile is a file that waits to go to the phone.
type PhoneFile struct {
	Ref     string `json:"ref"`
	Path    string `json:"path"`
	Caption string `json:"caption,omitempty"`
}

// forPhone lines a member's file up for the phone, and says for send_file's
// answer what happens to it. phoneLimit is 0 with no paired phone. Call with
// f.mu held.
func (f *Factory) forPhone(member, path, caption string, size int64, phoneLimit int) string {
	switch {
	case member != f.def.Foreman:
		return "It does not go to the owner's phone: only the Lead's files do."
	case phoneLimit <= 0:
		return "It does not go to a phone: none is paired."
	}
	was := f.st.PhoneFiles
	f.st.PhoneFiles = append(slices.Clone(was), PhoneFile{Ref: f.nextID("FILE"), Path: path, Caption: caption})
	if err := f.writeState(); err != nil {
		f.st.PhoneFiles = was
		return "It could not be lined up for the owner's phone: " + err.Error()
	}
	why := ""
	switch {
	case size == 0:
		why = "it is empty"
	case size > int64(phoneLimit):
		why = fmt.Sprintf("it is larger than %d MB", phoneLimit>>20)
	default:
		return "It is also being sent to the owner's phone."
	}
	return "It will not arrive on the owner's phone, since " + why + ": the phone gets one line that says so."
}

// PhoneFiles are the files that wait to go to the phone, oldest first.
func (f *Factory) PhoneFiles() []PhoneFile {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.st.PhoneFiles)
}

// PhoneFileSent forgets a file that has been taken over for sending.
func (f *Factory) PhoneFileSent(ref string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.st.PhoneFiles = slices.DeleteFunc(slices.Clone(f.st.PhoneFiles), func(x PhoneFile) bool { return x.Ref == ref })
	return f.writeState()
}

// ReadPhoneFile reads a file for the phone, at most limit+1 bytes, so that the
// caller sees one over its limit. It is checked again: it may have become a
// link out of the project since it was shown.
func (f *Factory) ReadPhoneFile(path string, limit int) ([]byte, error) {
	abs, err := f.Inside(path)
	if err != nil {
		return nil, err
	}
	// Before it is opened: opening a pipe would wait for its writer.
	info, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("it is not a file")
	}
	file, err := os.Open(abs)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, int64(limit)+1))
}
