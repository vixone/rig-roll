package factory

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// A small reader of shell commands for the fence (guard.go): enough to see
// where a git command would run and what a command names. It does not run
// or expand anything. A folder it cannot work out is not refused.

// In a word, a variable is varMark NAME varMark, and anything else that
// only the shell could know is unknownMark.
const (
	varMark     = "\x00"
	unknownMark = "\x01"
)

type shCmd struct {
	words  []string
	writes []string // targets of > and >>
	body   string   // its here-document
}

// shStep is a command, or the start or end of a subshell.
type shStep struct {
	open, close bool
	cmd         *shCmd
}

type shLex struct {
	s     string
	i     int
	steps []shStep
	cur   shCmd
	word  strings.Builder
	has   bool   // a word is being read
	redir string // the next word is the target of this redirect
	docs  []shDoc
}

type shDoc struct {
	end  string
	step int // the command's step, -1 while it is being read
	tabs bool
}

func (l *shLex) endWord() {
	if !l.has {
		return
	}
	w := l.word.String()
	l.word.Reset()
	l.has = false
	switch l.redir {
	case "":
		l.cur.words = append(l.cur.words, w)
	case ">":
		l.cur.writes = append(l.cur.writes, w)
	case "<<", "<<-":
		if strings.Trim(w, "0123456789") == "" {
			break // 1<<2 in arithmetic
		}
		l.docs = append(l.docs, shDoc{end: w, step: -1, tabs: l.redir == "<<-"})
	}
	l.redir = ""
}

func (l *shLex) endCmd() {
	l.endWord()
	l.redir = ""
	if len(l.cur.words) == 0 && len(l.cur.writes) == 0 && !l.waiting() {
		return
	}
	c := l.cur
	l.cur = shCmd{}
	l.steps = append(l.steps, shStep{cmd: &c})
	for i := range l.docs {
		if l.docs[i].step < 0 {
			l.docs[i].step = len(l.steps) - 1
		}
	}
}

func (l *shLex) waiting() bool {
	return len(l.docs) > 0 && l.docs[len(l.docs)-1].step < 0
}

// heredocs reads the bodies that start at the line after this newline.
func (l *shLex) heredocs() {
	for _, d := range l.docs {
		var body []string
		for l.i < len(l.s) {
			line, _, _ := strings.Cut(l.s[l.i:], "\n")
			l.i += len(line) + 1
			if d.tabs {
				line = strings.TrimLeft(line, "\t")
			}
			if line == d.end {
				break
			}
			body = append(body, line)
		}
		if d.step >= 0 {
			l.steps[d.step].cmd.body = strings.Join(body, "\n")
		}
	}
	l.docs = nil
}

func (l *shLex) add(s string) { l.word.WriteString(s); l.has = true }

// read reads commands up to the closing byte end (0 for the end of the
// text).
func (l *shLex) read(end byte) {
	depth := 0
	for l.i < len(l.s) {
		c := l.s[l.i]
		if c == end && depth == 0 {
			l.i++
			break
		}
		switch c {
		case ' ', '\t', '\r':
			l.endWord()
			l.i++
		case '\n':
			l.endCmd()
			l.i++
			l.heredocs()
		case ';', '|':
			l.endCmd()
			l.i++
		case '&':
			if l.i+1 < len(l.s) && l.s[l.i+1] == '>' {
				l.endWord()
				l.i++
				continue
			}
			l.endCmd()
			l.i++
		case '(':
			l.endCmd()
			l.steps = append(l.steps, shStep{open: true})
			depth++
			l.i++
		case ')':
			l.endCmd()
			if depth > 0 {
				l.steps = append(l.steps, shStep{close: true})
				depth--
			}
			l.i++
		case '>', '<':
			// A number right before it is the file descriptor.
			if w := l.word.String(); w != "" && strings.Trim(w, "0123456789") == "" {
				l.word.Reset()
				l.has = false
			}
			l.endWord()
			j := l.i
			for j < len(l.s) && strings.IndexByte("<>&|-", l.s[j]) >= 0 {
				if l.s[j] == '-' && l.s[l.i:j] != "<<" {
					break
				}
				j++
			}
			op := l.s[l.i:j]
			l.i = j
			switch {
			case op == "<<" || op == "<<-":
				l.redir = op
			case strings.HasPrefix(op, "<"):
				l.redir = "<" // read from: the word is dropped
				if op == "<<<" {
					l.redir = ""
				}
			case strings.HasSuffix(op, "&"):
				l.redir = "<" // 2>&1
			default:
				l.redir = ">"
			}
		case '#':
			if l.has {
				l.add("#")
				l.i++
				continue
			}
			for l.i < len(l.s) && l.s[l.i] != '\n' {
				l.i++
			}
		case '\\':
			if l.i+1 < len(l.s) {
				if l.s[l.i+1] != '\n' {
					l.add(l.s[l.i+1 : l.i+2])
				}
				l.i += 2
				continue
			}
			l.i++
		case '\'':
			j := strings.IndexByte(l.s[l.i+1:], '\'')
			if j < 0 {
				j = len(l.s) - l.i - 1
			}
			l.add(l.s[l.i+1 : l.i+1+j])
			l.i += j + 2
		case '"':
			l.i++
			l.quoted()
		case '$':
			l.dollar()
		case '`':
			l.i++
			l.substitution('`')
		default:
			l.add(l.s[l.i : l.i+1])
			l.i++
		}
	}
	l.endCmd()
}

func (l *shLex) quoted() {
	l.add("")
	for l.i < len(l.s) {
		switch c := l.s[l.i]; c {
		case '"':
			l.i++
			return
		case '\\':
			if l.i+1 < len(l.s) && strings.IndexByte("\"\\$`\n", l.s[l.i+1]) >= 0 {
				if l.s[l.i+1] != '\n' {
					l.add(l.s[l.i+1 : l.i+2])
				}
				l.i += 2
				continue
			}
			l.add("\\")
			l.i++
		case '$':
			l.dollar()
		case '`':
			l.i++
			l.substitution('`')
		default:
			l.add(l.s[l.i : l.i+1])
			l.i++
		}
	}
}

func isName(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

func (l *shLex) dollar() {
	l.i++
	if l.i >= len(l.s) {
		l.add("$")
		return
	}
	switch c := l.s[l.i]; {
	case c == '(':
		l.i++
		l.substitution(')')
	case c == '{':
		j := strings.IndexByte(l.s[l.i:], '}')
		if j < 0 {
			j = len(l.s) - l.i - 1
		}
		name := l.s[l.i+1 : max(l.i+1, l.i+j)]
		l.i += j + 1
		if strings.IndexFunc(name, func(r rune) bool { return r > 127 || !isName(byte(r)) }) >= 0 {
			l.add(unknownMark)
			return
		}
		l.add(varMark + name + varMark)
	case isName(c):
		j := l.i
		for j < len(l.s) && isName(l.s[j]) {
			j++
		}
		l.add(varMark + l.s[l.i:j] + varMark)
		l.i = j
	default:
		l.add("$")
	}
}

// substitution reads the commands of $(...) or `...`: they run in a
// subshell of their own, and the word they stand in is unknown.
func (l *shLex) substitution(end byte) {
	sub := &shLex{s: l.s, i: l.i}
	sub.read(end)
	l.i = sub.i
	l.steps = append(append(append(l.steps, shStep{open: true}), sub.steps...), shStep{close: true})
	l.add(unknownMark)
}

func lexShell(command string) []shStep {
	l := &shLex{s: command}
	l.read(0)
	return l.steps
}

// shRun walks the commands and keeps the folder they run in.
type shRun struct {
	fc      fence
	cwd     string // "" when it cannot be known
	vars    map[string]string
	stack   []string // pushd
	made    []string // folders that got a repository of their own in this command
	depth   int
	why     string
	touched bool
}

// shell judges a shell command: why it may not run, or "", and whether it
// may change something in the checkout (checkout.go).
func (fc fence) shell(command string) (why string, touched bool) {
	home, _ := os.UserHomeDir()
	r := &shRun{fc: fc, cwd: fc.cwd, vars: map[string]string{"HOME": home}}
	r.run(command)
	return r.why, r.touched && r.why == ""
}

func (r *shRun) run(command string) {
	if r.depth > 5 {
		return
	}
	r.depth++
	defer func() { r.depth-- }()
	type saved struct {
		cwd  string
		vars map[string]string
	}
	var subs []saved
	for _, s := range lexShell(command) {
		switch {
		case r.why != "":
			return
		case s.open:
			vars := map[string]string{}
			for k, v := range r.vars {
				vars[k] = v
			}
			subs = append(subs, saved{r.cwd, vars})
		case s.close:
			if n := len(subs); n > 0 {
				r.cwd, r.vars, subs = subs[n-1].cwd, subs[n-1].vars, subs[:n-1]
			}
		default:
			r.cmd(s.cmd)
		}
	}
}

// expand puts the known variables into a word; ok is false when some part
// only the shell could know.
func (r *shRun) expand(w string) (string, bool) {
	ok := !strings.Contains(w, unknownMark)
	parts := strings.Split(w, varMark)
	for i := 1; i < len(parts); i += 2 {
		v, known := r.vars[parts[i]]
		if parts[i] == "PWD" {
			v, known = r.cwd, r.cwd != ""
		}
		if !known {
			v, ok = unknownMark, false
		}
		parts[i] = v
	}
	return strings.Join(parts, ""), ok
}

// value is a word with its known variables put in, or unknownMark whole when
// some part only the shell could know.
func (r *shRun) value(w string) string {
	v, known := r.expand(w)
	if !known {
		return unknownMark
	}
	return v
}

// dir is the folder a word names from base, "" when it cannot be known.
func (r *shRun) dir(base, w string) string {
	v, ok := r.expand(w)
	if !ok || v == "" || base == "" && !filepath.IsAbs(v) && !strings.HasPrefix(v, "~") {
		return ""
	}
	return absPath(base, v)
}

func assignment(w string) (name, value string, ok bool) {
	name, value, ok = strings.Cut(w, "=")
	if !ok || name == "" || strings.IndexFunc(name, func(r rune) bool { return r > 127 || !isName(byte(r)) }) >= 0 {
		return "", "", false
	}
	return name, value, true
}

func (r *shRun) cmd(c *shCmd) {
	words := c.words
	env := map[string]string{}
	// What stands before the command's name.
prefix:
	for len(words) > 0 {
		if name, value, ok := assignment(words[0]); ok {
			env[name], words = r.value(value), words[1:]
			continue
		}
		switch path.Base(words[0]) {
		case "if", "then", "else", "elif", "do", "while", "until", "!", "{", "}", "command", "builtin", "exec", "nohup", "sudo", "nice", "time", "env", "xargs", "stdbuf":
		case "timeout":
			for len(words) > 1 && strings.HasPrefix(words[1], "-") {
				words = words[1:]
			}
			if len(words) > 1 {
				words = words[1:] // the duration
			}
		default:
			break prefix
		}
		words = words[1:]
		for len(words) > 0 && strings.HasPrefix(words[0], "-") {
			words = words[1:]
		}
	}
	for _, w := range c.writes {
		if p := r.dir(r.cwd, w); p != "" && r.fc.inCheckout(realPath(p)) {
			r.touched = true
		}
	}
	if len(words) == 0 {
		for k, v := range env {
			r.vars[k] = v
		}
		return
	}
	name, args := path.Base(words[0]), words[1:]
	switch name {
	case "cd", "pushd":
		for len(args) > 1 && strings.HasPrefix(args[0], "-") {
			args = args[1:]
		}
		if name == "pushd" {
			r.stack = append(r.stack, r.cwd)
		}
		switch {
		case len(args) == 0:
			r.cwd = r.vars["HOME"]
		case args[0] == "-":
			r.cwd = ""
		default:
			r.cwd = r.dir(r.cwd, args[0])
		}
		return
	case "popd":
		if n := len(r.stack); n > 0 {
			r.cwd, r.stack = r.stack[n-1], r.stack[:n-1]
		}
		return
	case "export":
		for _, a := range args {
			if k, v, ok := assignment(a); ok {
				r.vars[k] = r.value(v)
			}
		}
		return
	case "sh", "bash", "zsh", "dash", "ksh":
		for i, a := range args {
			if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a, "c") && i+1 < len(args) {
				r.sub(args[i+1])
				return
			}
		}
		if c.body != "" {
			r.sub(c.body)
			return
		}
	case "eval":
		r.sub(strings.Join(args, " "))
		return
	case "git":
		r.git(args, env)
		return
	}
	if !reads(name, args) {
		r.touches(r.cwd, args, c.body)
	}
}

// sub runs a script given as a word, in a shell of its own.
func (r *shRun) sub(script string) {
	script, _ = r.expand(script)
	cwd := r.cwd
	r.run(script)
	r.cwd = cwd
}

// reads reports whether a command only reads what it is given.
func reads(name string, args []string) bool {
	has := func(flags ...string) bool {
		for _, a := range args {
			for _, f := range flags {
				if strings.HasPrefix(a, f) {
					return true
				}
			}
		}
		return false
	}
	switch name {
	case "for", "done", "fi", "esac", "ls", "cat", "head", "tail", "grep", "rg", "wc", "pwd", "stat", "file", "tree", "du", "diff", "less", "more",
		"echo", "printf", "which", "test", "[", "[[", "true", "false", "uniq", "cut", "jq", "basename", "dirname", "realpath", "readlink":
		return true
	case "find":
		return !has("-delete", "-exec", "-ok", "-fprint", "-fls")
	case "sed":
		return !has("-i", "--in-place")
	case "sort":
		return !has("-o", "--output")
	}
	return false
}

// touches marks the command as one that may change the checkout: it runs
// there, or names a file there.
func (r *shRun) touches(cwd string, args []string, body string) {
	if r.fc.root == "" {
		return
	}
	if cwd != "" && r.fc.inCheckout(realPath(cwd)) {
		r.touched = true
		return
	}
	for _, a := range append([]string{body}, args...) {
		v, _ := r.expand(a)
		if _, after, ok := strings.Cut(v, "="); ok && strings.HasPrefix(v, "-") {
			v = after
		}
		if v == "" {
			continue
		}
		if !strings.ContainsAny(v, "\n"+unknownMark) && (cwd != "" || filepath.IsAbs(v)) {
			if r.fc.inCheckout(realPath(absPath(cwd, v))) {
				r.touched = true
				return
			}
		}
		// A path inside a script or a string: python -c "open('/p/x','w')".
		for _, root := range []string{r.fc.root, r.fc.given} {
			for rest := v; ; {
				i := strings.Index(rest, root)
				if i < 0 {
					break
				}
				rest = rest[i:]
				end := strings.IndexAny(rest, "\"' \t\n),;:"+unknownMark)
				if end < 0 {
					end = len(rest)
				}
				if r.fc.inCheckout(realPath(filepath.Clean(rest[:end]))) {
					r.touched = true
					return
				}
				rest = rest[max(end, 1):]
			}
		}
	}
}

// gitChanges are the git commands refused in a read-only folder: they
// commit, move the branch, or put files aside or back.
var gitChanges = map[string]bool{
	"commit": true, "reset": true, "switch": true, "checkout": true, "stash": true, "merge": true,
	"rebase": true, "cherry-pick": true, "revert": true, "restore": true, "pull": true, "am": true, "clean": true,
}

func (r *shRun) git(args []string, env map[string]string) {
	dir := r.cwd
	setting := func(k string) string {
		if v, ok := env[k]; ok {
			return v
		}
		return r.vars[k]
	}
	gitDir, workTree := setting("GIT_DIR"), setting("GIT_WORK_TREE")
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		flag, value, has := strings.Cut(args[0], "=")
		args = args[1:]
		switch flag {
		case "-C", "-c", "--git-dir", "--work-tree", "--namespace", "--config-env":
			if !has && len(args) > 0 {
				value, args = args[0], args[1:]
			}
		}
		switch flag {
		case "-C":
			dir = r.dir(dir, value)
		case "--git-dir":
			gitDir = value
		case "--work-tree":
			workTree = value
		}
	}
	if len(args) == 0 {
		return
	}
	sub, rest := args[0], args[1:]
	// The arguments that are not flags.
	var names []string
	for _, a := range rest {
		if !strings.HasPrefix(a, "-") {
			names = append(names, a)
		}
	}
	first := ""
	if len(names) > 0 {
		first = names[0]
	}
	has := func(flags ...string) bool {
		for _, a := range rest {
			for _, f := range flags {
				if a == f {
					return true
				}
			}
		}
		return false
	}
	switch sub {
	case "init", "clone":
		to := first
		if sub == "clone" {
			if n := len(names); n > 1 {
				to = names[n-1]
			} else if n == 1 {
				to = strings.TrimSuffix(path.Base(names[0]), ".git")
			}
		}
		if to == "" {
			to = "."
		}
		// A repository made in the checkout's own top folder is the checkout.
		if p := r.dir(dir, to); p != "" && (r.fc.root == "" || !same(p, r.fc.root)) {
			r.made = append(r.made, p)
		}
	case "log", "show", "diff", "status", "blame", "rev-parse", "rev-list", "ls-files", "ls-tree", "cat-file", "grep",
		"describe", "shortlog", "for-each-ref", "merge-base", "name-rev", "check-ignore":
		return
	case "stash":
		if first == "list" || first == "show" {
			return
		}
	case "clean":
		if has("-n", "--dry-run") {
			return
		}
	case "branch", "tag", "remote":
		if first == "" && !has("-d", "-D", "-m", "-M", "-f") {
			return
		}
	case "worktree":
		if first == "list" {
			return
		}
	case "config":
		if has("--get", "--get-all", "--list", "-l") {
			return
		}
	}
	// The folders the command works on.
	var at []string
	if gitDir != "" {
		if g := r.dir(dir, gitDir); g != "" {
			if r.fc.root != "" && same(g, filepath.Join(r.fc.root, ".git")) {
				g = r.fc.root
			}
			at = append(at, g)
		}
		if workTree != "" {
			if w := r.dir(dir, workTree); w != "" {
				at = append(at, w)
			}
		}
	} else if workTree != "" {
		at = append(at, r.dir(dir, workTree), dir)
	} else {
		at = append(at, dir)
	}
	for _, d := range at {
		if d == "" {
			continue
		}
		if sub == "push" && r.ownRepository(realPath(d)) {
			r.why = noPush
			return
		}
		if gitChanges[sub] {
			if why := r.refusal(realPath(d)); why != "" {
				r.why = why
				return
			}
		}
		r.touches(d, rest, "")
	}
}

const noPush = "rig-roll did not allow this: Members do not push. Commit your work and hand it over; rig-roll itself sends merged work to the git address when the owner has turned that on."

// ownRepository says whether folder d is in the checkout's repository: the
// checkout itself or one of its worktrees. A repository a member made of its
// own is not.
func (r *shRun) ownRepository(d string) bool {
	root := r.fc.root
	return !r.isMade(d) && root != "" && same(commonDir(d), commonDir(root))
}

// isMade says whether folder d is in a repository the command made itself.
func (r *shRun) isMade(d string) bool {
	for _, m := range r.made {
		if inside(m, d) {
			return true
		}
	}
	return false
}

// commonDir is the git folder a repository's worktrees share, for a folder
// of it; "" when d is in none.
func commonDir(d string) string {
	for ; ; d = filepath.Dir(d) {
		g := filepath.Join(d, ".git")
		if info, err := os.Lstat(g); err == nil {
			if !info.IsDir() {
				// A worktree: a file that names its git folder.
				data, _ := os.ReadFile(g)
				to, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir:")
				if !ok {
					return ""
				}
				g = absPath(d, strings.TrimSpace(to))
				if data, err := os.ReadFile(filepath.Join(g, "commondir")); err == nil {
					g = absPath(g, strings.TrimSpace(string(data)))
				}
			}
			return realPath(g)
		}
		if filepath.Dir(d) == d {
			return ""
		}
	}
}

// refusal is why git may not change the repository of folder d.
func (r *shRun) refusal(d string) string {
	if r.isMade(d) {
		return ""
	}
	if r.fc.root != "" && inside(r.fc.root, d) {
		// The repository d belongs to: a worktree or a clone has a .git
		// of its own; any other folder in the checkout is the checkout.
		for a := d; ; a = filepath.Dir(a) {
			if _, err := os.Lstat(filepath.Join(a, ".git")); err == nil || same(a, r.fc.root) {
				if same(a, r.fc.root) {
					return onlyByMerge + " Run it in your worktree: " + r.fc.work
				}
				break
			}
			if filepath.Dir(a) == a {
				break
			}
		}
	}
	if dir := r.fc.linkedOver(d); dir != "" && !r.fc.isOpen(d) {
		return fmt.Sprintf(readOnly, dir, r.fc.work)
	}
	return ""
}
