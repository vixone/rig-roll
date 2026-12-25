package web

import (
	"math"
	"regexp"
	"strings"
	"testing"
)

// Every colour of the page is one of the tokens at the head of its style
// (DESIGN.md, Colors). The rest of the style, and the script, name a token.
// What a colour stands for, not how the page looks, stays with its list in
// the script: the roles, the links between factories, and the charts.
func TestEveryColourIsAToken(t *testing.T) {
	raw := regexp.MustCompile(`#[0-9A-Fa-f]{3,8}\b|rgba?\(|hsla?\(`)
	all := string(page)
	open, end := strings.LastIndex(all, ":root{"), strings.Index(all, "</style>")
	if open < 0 || end < open {
		t.Fatal("the page's style does not start with its tokens")
	}
	tokens := all[open : open+strings.Index(all[open:], "\n}")]
	if !raw.MatchString(tokens) {
		t.Fatal("the tokens hold no colours")
	}
	style := regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(strings.Replace(all[open:end], tokens, "", 1), "")
	for _, line := range strings.Split(style, "\n") {
		if m := raw.FindString(line); m != "" {
			t.Errorf("the style has the colour %s outside the tokens: %.120s", m, line)
		}
	}
	src := pageScript(t)
	src = regexp.MustCompile(`(?s)\nconst ROLES = \{.*?\n\};`).ReplaceAllString(src, "")
	src = regexp.MustCompile(`\nconst (EXTRA|LINK_COLOURS|AN_CATS|SEAT_FILLS) = .*`).ReplaceAllString(src, "")
	for _, line := range strings.Split(src, "\n") {
		if m := raw.FindString(line); m != "" && !strings.HasPrefix(strings.TrimSpace(line), "//") && !strings.Contains(line, "const EV = {") {
			t.Errorf("the script has the colour %s: %.160s", m, strings.TrimSpace(line))
		}
	}
	// A token that is used is defined.
	for _, m := range regexp.MustCompile(`var\((--[a-z0-9-]+)\)`).FindAllStringSubmatch(all, -1) {
		if strings.HasPrefix(m[1], "--z-") { // the layers: layers_test.go
			continue
		}
		if !strings.Contains(tokens, m[1]+":") && !strings.Contains(all, "'"+m[1]+": ") {
			t.Errorf("%s is used and not defined", m[1])
		}
	}
}

// Words are readable on every ground they stand on: 4.5 to 1 or more, for
// the inks and for the colours that carry a word.
func TestTheInksAreReadable(t *testing.T) {
	all := string(page)
	val := func(name string) [3]float64 {
		m := regexp.MustCompile(name + `:\s*#([0-9A-Fa-f]{6})\b`).FindStringSubmatch(all)
		if m == nil {
			t.Fatalf("no token %s", name)
		}
		return rgb(m[1])
	}
	for _, ink := range []string{"--ink", "--soft", "--mute", "--accent", "--you", "--ok", "--bad"} {
		for _, ground := range []string{"--bg", "--side", "--card"} {
			if c := contrast(val(ink), val(ground)); c < 4.5 {
				t.Errorf("%s on %s is %.2f to 1", ink, ground, c)
			}
		}
	}
}

func rgb(hex string) (c [3]float64) {
	for i := range c {
		n := 0
		for _, r := range strings.ToLower(hex[i*2 : i*2+2]) {
			n = n*16 + strings.IndexRune("0123456789abcdef", r)
		}
		c[i] = float64(n) / 255
	}
	return c
}

func contrast(a, b [3]float64) float64 {
	lum := func(c [3]float64) float64 {
		for i, v := range c {
			if v <= 0.03928 {
				c[i] = v / 12.92
			} else {
				c[i] = math.Pow((v+0.055)/1.055, 2.4)
			}
		}
		return 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2]
	}
	x, y := lum(a), lum(b)
	if x < y {
		x, y = y, x
	}
	return (x + 0.05) / (y + 0.05)
}
