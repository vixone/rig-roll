package skills

import "embed"

// The skills rig-roll carries in the binary: skills/<name>/SKILL.md.
//
//go:embed skills
var builtins embed.FS

// Builtin is the SKILL.md of a skill rig-roll carries and its description.
// A name it does not carry gives nothing.
func Builtin(name string) ([]byte, string) {
	text, _ := builtins.ReadFile("skills/" + name + "/SKILL.md")
	f, _ := parseFront(text)
	return text, f.description
}
