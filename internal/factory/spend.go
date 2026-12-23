package factory

import "fmt"

// limitToday is today's spend limit with what the owner raised; 0 is none.
// The caller holds f.mu.
func (f *Factory) limitToday() float64 {
	l := f.st.Config.spendLimit()
	if l == 0 {
		return 0
	}
	return l + f.st.Config.Raised[today()]
}

// overLimit says whether today's spend has reached the limit. The caller
// holds f.mu.
func (f *Factory) overLimit() bool {
	l := f.limitToday()
	return l > 0 && f.st.Spend[today()] >= l
}

// ErrSpendLimit refuses team work once the factory reached its limit.
func (f *Factory) errSpendLimit() error {
	return fmt.Errorf("%s reached today's spend limit of %.2f USD. The owner can raise it on the card, or in Settings, Spend.", f.Name, f.limitToday())
}

// spendCardOpen says whether a spend card waits for the owner. The caller
// holds f.mu.
func (f *Factory) spendCardOpen() bool {
	for _, it := range f.items {
		if d := it.pending(); d != nil && d.Kind == "spend" {
			return true
		}
	}
	return false
}

func usd(v float64) string { return fmt.Sprintf("%.2f USD", v) }

// SpendToday is what the factory spent today.
func (f *Factory) SpendToday() float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.st.Spend[today()]
}

// AddSpend counts spend for today, as if Pi had reported it (tests).
func (f *Factory) AddSpend(v float64) {
	f.mu.Lock()
	f.st.Spend[today()] += v
	f.saveState()
	f.wakeScale()
	f.mu.Unlock()
}
