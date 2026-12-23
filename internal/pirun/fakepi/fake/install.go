package fake

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// install is the fake's "pi --agent-dir dir install npm:name@version": it
// writes the package as Pi would. FAKEPI_INSTALL_DELAY_MS makes it slow,
// FAKEPI_INSTALL_FAIL makes it fail with that as its last line, and with
// FAKEPI_INSTALL_EMPTY it ends well and installs nothing.
func install(dir, source string) {
	ms, _ := strconv.Atoi(os.Getenv("FAKEPI_INSTALL_DELAY_MS"))
	time.Sleep(time.Duration(ms) * time.Millisecond)
	fmt.Println("Installing " + source + "...")
	name := strings.TrimPrefix(source, "npm:")
	version := ""
	if i := strings.LastIndex(name, "@"); i > 0 {
		name, version = name[:i], name[i+1:]
	}
	pkg := filepath.Join(dir, "npm", "node_modules", filepath.FromSlash(name))
	put := func(rel, text string) {
		p := filepath.Join(pkg, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o755)
	}
	if last := os.Getenv("FAKEPI_INSTALL_FAIL"); last != "" {
		put("half", "a part of the package")
		fmt.Fprintf(os.Stderr, "npm error code ECONNREFUSED\n\x1b[31m%s\x1b[39m\n\n", last)
		os.Exit(1)
	}
	if os.Getenv("FAKEPI_INSTALL_EMPTY") != "" {
		return
	}
	var manifest string
	if strings.HasSuffix(name, "pi-impeccable") {
		manifest = `"skills":["./skills"]`
		put("skills/impeccable/SKILL.md", "---\nname: impeccable\ndescription: design\n---\nDesign.\n")
		put("skills/impeccable/scripts/impeccable", "#!/bin/sh\necho ok\n")
	} else {
		manifest = `"extensions":["./dist"]`
		put("dist/index.js", "export default function () {}\n")
	}
	put("package.json", `{"name":"`+name+`","version":"`+version+`","pi":{`+manifest+`}}`)
	b, _ := json.Marshal(map[string][]string{"packages": {source}})
	os.WriteFile(filepath.Join(dir, "settings.json"), b, 0o644)
	fmt.Println("Installed " + source)
}
