package web

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The owner's word is "fixed" (T-54), never "pin": not in the server's
// texts, the members' tool descriptions, nor the workers' prompts the
// owner reads in the Prompt box. Field names such as the API's "pin" stay;
// struct tags are not texts.
func TestTheServerNeverSaysPin(t *testing.T) {
	word := regexp.MustCompile(`(?i)\bpin(ned|ning|s)?\b`)
	root := filepath.Join("..", "..")
	for _, dir := range []string{"internal/factory", "internal/web", "internal/hub", "internal/ofs", "."} {
		files, _ := filepath.Glob(filepath.Join(root, dir, "*.go"))
		fs := token.NewFileSet()
		for _, fn := range files {
			if strings.HasSuffix(fn, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(fs, fn, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			tags := map[*ast.BasicLit]bool{}
			ast.Inspect(f, func(n ast.Node) bool {
				if fl, ok := n.(*ast.Field); ok && fl.Tag != nil {
					tags[fl.Tag] = true
				}
				if bl, ok := n.(*ast.BasicLit); ok && bl.Kind == token.STRING && !tags[bl] && word.MatchString(bl.Value) {
					t.Errorf("%s says %s", fs.Position(bl.Pos()), bl.Value)
				}
				return true
			})
		}
	}
	var texts []string
	for _, pat := range []string{"templates/*/workers/*/*.md", "factory/workers/*/*.md", "internal/factory/*.ts"} {
		m, _ := filepath.Glob(filepath.Join(root, pat))
		texts = append(texts, m...)
	}
	if len(texts) < 3 {
		t.Fatalf("found only %v", texts)
	}
	for _, fn := range texts {
		b, err := os.ReadFile(fn)
		if err != nil {
			t.Fatal(err)
		}
		if w := word.FindString(string(b)); w != "" {
			t.Errorf("%s says %q", fn, w)
		}
	}
}
