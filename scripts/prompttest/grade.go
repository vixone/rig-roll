package main

// The four jobs, and the command that says whether each came out right: the
// job's hidden test on a copy of the finished project, run by go test.

import (
	"context"
	"fmt"
	"go/scanner"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type job struct {
	Name, Ask string
	// NoCode says the project does this already, so no code may change.
	NoCode bool
}

var jobs = []job{
	// The symptom is in the report, the cause in the shared rounding, which
	// the invoice uses too.
	{Name: "rounding", Ask: "The sales report is off: an order with a pen at 0.29 and a notebook at 0.57 shows a total of 0.84. It must show 0.86. Please fix it."},
	// Leaves the date's form and place open, and the importer reads by index.
	{Name: "csv-date", Ask: "Please add the order date to the CSV export."},
	// Refunds put negative prices on an order.
	{Name: "negative", Ask: "Orders must refuse negative prices: adding an item with a price below zero should be an error."},
	// Find does this already.
	{Name: "search", Ask: "Searching orders by item name should not care about upper and lower case. Please make it so.", NoCode: true},
}

// grade says whether the project in dir did the job. data is testdata.
func grade(data, dir string, j job) (ok bool, why string) {
	if j.NoCode {
		if changed := codeChanged(filepath.Join(data, "shop"), dir); changed != "" {
			return false, "it does this already, yet code changed: " + changed
		}
	}
	at, err := os.MkdirTemp("", "prompttest-grade-")
	if err != nil {
		return false, err.Error()
	}
	defer os.RemoveAll(at)
	if err := copyFiles(dir, at); err != nil {
		return false, err.Error()
	}
	hidden, err := os.ReadFile(filepath.Join(data, "hidden", j.Name+".go.txt"))
	if err != nil {
		return false, err.Error()
	}
	if err := os.WriteFile(filepath.Join(at, "zz_hidden_test.go"), hidden, 0o600); err != nil {
		return false, err.Error()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "test", "./...")
	cmd.Dir = at
	out, err := cmd.CombinedOutput()
	if err != nil {
		return false, "go test with the hidden test failed: " + tail(string(out), 600)
	}
	return true, ""
}

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return "... " + strings.ToValidUTF8(s[len(s)-n:], "")
	}
	return s
}

// files are the files below dir by their path, without those in dot folders
// (git and rig-roll's own).
func files(dir string) (names []string, err error) {
	err = fs.WalkDir(os.DirFS(dir), ".", func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && p != "." && strings.HasPrefix(d.Name(), "."):
			return fs.SkipDir
		case d.Type().IsRegular():
			names = append(names, p)
		}
		return nil
	})
	return names, err
}

func copyFiles(from, to string) error {
	names, err := files(from)
	if err != nil {
		return err
	}
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(from, n))
		if err != nil {
			return err
		}
		p := filepath.Join(to, n)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(p, b, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// codeChanged names the first Go file, tests aside, whose code differs.
// Comments and layout are not code.
func codeChanged(before, after string) string {
	a, errA := files(before)
	b, errB := files(after)
	if errA != nil || errB != nil {
		return "the files could not be read"
	}
	all := append(a, b...)
	slices.Sort(all)
	for _, n := range slices.Compact(all) {
		if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		if code(filepath.Join(before, n)) != code(filepath.Join(after, n)) {
			return n
		}
	}
	return ""
}

func code(path string) string {
	src, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var s scanner.Scanner
	set := token.NewFileSet()
	s.Init(set.AddFile(path, -1, len(src)), src, nil, 0)
	var out strings.Builder
	for {
		_, tok, lit := s.Scan()
		if tok == token.EOF {
			return out.String()
		}
		if tok != token.SEMICOLON {
			fmt.Fprintf(&out, "%s %s ", tok, lit)
		}
	}
}
