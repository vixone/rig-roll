package web

import (
	"regexp"
	"strings"
	"testing"
)

// A look that many places share is one class in the stylesheet, or one custom
// property, and is not typed into the places again.
func TestASharedLookIsSetInOnePlace(t *testing.T) {
	src := string(page)
	for _, class := range []string{".veil", ".dlg", ".para", ".quiet", ".field", ".foot", ".tick", ".ellip", ".mono"} {
		rule := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(class) + `\{`)
		if n := len(rule.FindAllString(src, -1)); n != 1 {
			t.Errorf("%s has %d rules of its own, want 1", class, n)
		}
	}
	// The font stack is named twice: the two font files and --mono.
	if n := strings.Count(src, "Geist Mono"); n != 3 {
		t.Errorf("Geist Mono is written %d times; use var(--mono) or the class mono", n)
	}
	script := pageScript(t)
	for what, typed := range map[string]string{
		"a window's backdrop":  `z-index: var\(--z-window\)`,
		"a window's box":       `border: 1px solid var\(--line2\); background: var\(--pop\); overflow: hidden|border-radius: 14px; border: 1px solid var\(--line2\)`,
		"a paragraph":          `h\('(p|h[1-6])', \{[^}\n]*style: '[^'\n]*margin: 0; font-size: 13px`,
		"small grey text":      `h\('[a-z0-9]+', \{[^\n]{0,80}style: '[^'\n]*font-size: 12px;[^'\n]*color: var\(--mute\)`,
		"a text field":         `SET_FIELD|popArea|border-radius: 7px; border: 1px solid ' \+|border-radius: 7px; border: 1px solid var\(--edge\); background: var\(--bg\); (resize|font|padding)`,
		"a window's foot":      `justify-content: flex-end; gap: 8px; flex-wrap: wrap|flex-wrap: wrap; justify-content: flex-end; gap: 8px'|justify-content: flex-end; gap: 8px' \}`,
		"text cut off":         `style: '[^'\n]*text-overflow: ellipsis`,
		"a phone's choice row": `align-items: flex-start; cursor: pointer`,
	} {
		if m := regexp.MustCompile(typed).FindString(script); m != "" {
			t.Errorf("%s is typed out again instead of its class: %s", what, m)
		}
	}
}
