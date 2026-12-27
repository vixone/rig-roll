package platform

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
)

// RandomHex is n random bytes in hex: ids and tokens.
func RandomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Bell wakes everyone who listens. The zero value is ready.
type Bell struct {
	mu   sync.Mutex
	subs map[chan struct{}]struct{}
}

// Subscribe returns a channel Ring signals, and what takes it off again.
func (b *Bell) Subscribe() (chan struct{}, func()) {
	c := make(chan struct{}, 1)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.subs == nil {
		b.subs = map[chan struct{}]struct{}{}
	}
	b.subs[c] = struct{}{}
	return c, func() { b.mu.Lock(); delete(b.subs, c); b.mu.Unlock() }
}

// Ring signals every listener and waits for none.
func (b *Bell) Ring() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for c := range b.subs {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}
