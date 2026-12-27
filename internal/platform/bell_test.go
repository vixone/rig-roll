package platform

import "testing"

func TestRandomHex(t *testing.T) {
	a, b := RandomHex(8), RandomHex(8)
	if len(a) != 16 || a == b {
		t.Fatalf("got %q and %q", a, b)
	}
}

func TestBell(t *testing.T) {
	var bell Bell
	bell.Ring() // nobody listens yet
	one, stop := bell.Subscribe()
	two, _ := bell.Subscribe()
	bell.Ring()
	bell.Ring() // a listener that has not looked yet keeps one signal
	for _, c := range []chan struct{}{one, two} {
		if len(c) != 1 {
			t.Fatalf("got %d signals", len(c))
		}
		<-c
	}
	stop()
	bell.Ring()
	if len(one) != 0 || len(two) != 1 {
		t.Fatalf("after stop: %d and %d", len(one), len(two))
	}
}
