package skills

import "embed"

// The skills rig-roll carries in the binary: skills/<name>/SKILL.md.
//
//go:embed skills
var builtins embed.FS

// RolePrompts is the guide to writing a role prompt, beside task-writing's
// SKILL.md. The New factory chat gets a copy too.
func RolePrompts() []byte {
	text, _ := builtins.ReadFile("skills/task-writing/role-prompts.md")
	return text
}

// BuiltinFiles are the files of a skill rig-roll carries, by name.
func BuiltinFiles(name string) map[string][]byte {
	out := map[string][]byte{}
	entries, _ := builtins.ReadDir("skills/" + name)
	for _, e := range entries {
		out[e.Name()], _ = builtins.ReadFile("skills/" + name + "/" + e.Name())
	}
	return out
}

// Builtin is the SKILL.md of a skill rig-roll carries and its description.
// A name it does not carry gives nothing.
func Builtin(name string) ([]byte, string) {
	text, _ := builtins.ReadFile("skills/" + name + "/SKILL.md")
	f, _ := parseFront(text)
	return text, f.description
}
