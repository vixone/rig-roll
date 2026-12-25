package shop

import (
	"fmt"
	"strings"
)

// Invoice is the bill for one order.
func Invoice(o Order) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Invoice %s\n", o.ID)
	for _, l := range o.Lines {
		fmt.Fprintf(&b, "%s  %d x %s  %s\n", l.Item, l.Qty, Money(Cents(l.Price)), Money(Cents(l.Price)*int64(l.Qty)))
	}
	fmt.Fprintf(&b, "Due  %s\n", Money(o.Total()))
	return b.String()
}
