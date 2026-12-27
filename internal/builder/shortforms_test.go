package builder

import "rigroll/internal/hub"

// Confirm is ConfirmFrom with no git address; only the tests call it.
func (b *Builder) Confirm(chat, name, folder string, provider ...string) (*hub.Created, error) {
	return b.ConfirmFrom(chat, name, folder, hub.GitSource{}, provider...)
}
