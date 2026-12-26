package factory

// Pi with no sign-in, or one that has expired or been refused (T-183): its
// own error is replaced by plain words with the command that signs in.

import (
	"errors"
	"regexp"
	"strings"
)

// noProvider is the provider and model Pi names while it has no sign-in at
// all. Neither is kept: Pi ends if it is asked to start on them.
const noProvider = "unknown"

var (
	piRefused = regexp.MustCompile(`^Pi refused \w+: `)
	// Pi's dist/core/auth-guidance.js and agent-session.js; pi-ai's api/*.js.
	signInMissing = regexp.MustCompile(`^(?:No API key found for (?:the selected model|(\S+?))\.(?:\s|$)|No API key for provider: (\S+)|No model selected|No models available)`)
	// agent-session.js; pi-ai's auth/resolve.js. Either can also be the network.
	signInRenew = regexp.MustCompile(`^(?:Authentication failed for "([^"]+)"|OAuth refresh failed for ([^\s:]+))`)
	// The providers' own answers (Anthropic, OpenAI, OpenRouter, Google).
	signInRefused = regexp.MustCompile(`^401\b|authentication_error|API_KEY_INVALID`)
)

// signInWhy says in plain words what a Pi error says about the sign-in, with
// the command that signs in, or "" when it is about something else.
func signInWhy(said, command string) string {
	said = piRefused.ReplaceAllString(said, "")
	if p := signInMissing.FindStringSubmatch(said); p != nil {
		to := ""
		if p[1]+p[2] != "" {
			to = " to " + p[1] + p[2]
		}
		return "Pi is not signed in" + to + ". To sign in, run: " + command + "."
	}
	if p := signInRenew.FindStringSubmatch(said); p != nil {
		return "Pi could not renew the sign-in for " + p[1] + p[2] + ": it may have expired, or the network is down. To sign in again, run: " + command + "."
	}
	if signInRefused.MatchString(said) {
		return "the sign-in has expired or was refused. To sign in again, run: " + command + "."
	}
	return ""
}

// laneWords is what a lane card says: the summary's first line, clipped,
// unless it holds the sign-in command, which the owner copies from there.
func (f *Factory) laneWords(summary string) string {
	if c := f.opt.SignIn; c != "" && strings.Contains(summary, c) {
		return summary
	}
	return ClipRunes(firstLine(summary), 300)
}

// signInError is a fault that only signing in mends: it is not tried again.
type signInError struct{ text string }

func (e *signInError) Error() string { return e.text }

func isSignIn(err error) bool {
	var e *signInError
	return errors.As(err, &e)
}

// signInFault is a Pi error about the sign-in in plain words, or nil. The
// member's Pi starts again before its next turn, to see the new sign-in.
func (m *Member) signInFault(said string) error {
	why := signInWhy(said, m.f.opt.SignIn)
	if why == "" {
		return nil
	}
	m.f.mu.Lock()
	name := m.displayName()
	m.f.mu.Unlock()
	m.mu.Lock()
	m.needRestart = true
	m.mu.Unlock()
	return &signInError{name + " cannot work: " + why}
}

// signInRefusal is the error of a prompt Pi did not take. One about the
// sign-in is said in plain words, in the member's chat too.
func (m *Member) signInRefusal(err error) error {
	e := m.signInFault(err.Error())
	if e == nil {
		return err
	}
	m.f.emit(Event{Kind: "error", Member: m.Name, Copy: m.Copy, Text: e.Error()})
	return e
}
