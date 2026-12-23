package builder

import (
	"errors"
	"strings"

	"rigroll/internal/hub"
)

// The dialog has one Project folder line. The page sends what it says with
// each message, and the builder writes into it.

// SetLine keeps what the owner's line says. While the builder answers, its
// own word for the line stands.
func (b *Builder) SetLine(chat, line string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if c := b.chat[chat]; c != nil && !c.Thinking {
		c.Folder = strings.TrimSpace(line)
	}
}

// SetFolder puts a folder the owner named in the chat into the line.
func (b *Builder) SetFolder(chat, folder string) (string, error) {
	c := b.chatFor(chat, "factory")
	if c == nil {
		return "", errors.New("This dialog is not for a new factory.")
	}
	dir, isNew, err := b.opt.Hub.Folder(folder)
	if err != nil {
		return "", err
	}
	b.mu.Lock()
	c.show(dir)
	b.mu.Unlock()
	said := "The Project folder line now shows " + dir + "."
	if name := b.factoryIn(dir); name != "" {
		said += " The factory \"" + name + "\" already works there, and one folder has one factory: ask for another folder."
	} else if isNew {
		said += " It does not exist yet; rig-roll makes it when the owner launches."
	}
	return said, nil
}

// show puts a folder the builder chose into the line; the owner's own
// spelling of the same folder stays. The caller holds b.mu.
func (c *Chat) show(dir string) {
	if old, _, err := hub.Folder(c.Folder); err != nil || old != dir {
		c.Folder = dir
	}
	c.told = c.Folder
}

// lineNote is what the builder is told about the line: at the first message,
// and then when it has changed. The caller holds b.mu.
func (c *Chat) lineNote(first bool) string {
	if !first && c.Folder == c.told {
		return ""
	}
	c.told = c.Folder
	if c.Folder == "" {
		return "The Project folder line is empty."
	}
	return "The Project folder line says: " + c.Folder
}
