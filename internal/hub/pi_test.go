package hub

import "testing"

// Inside the Docker image Pi is signed in from the owner's own shell, into
// the container.
func TestTheSignInCommandInsideDocker(t *testing.T) {
	if got := signInCommand("/home/me/.rig-roll/pi-agent", false); got != "pi --agent-dir /home/me/.rig-roll/pi-agent   (then type /login)" {
		t.Errorf("outside: %q", got)
	}
	if got := signInCommand("/home/rigroll/.rig-roll/pi-agent", true); got != "docker compose exec -it rig-roll pi --agent-dir /home/rigroll/.rig-roll/pi-agent   (then type /login)" {
		t.Errorf("inside: %q", got)
	}
}
