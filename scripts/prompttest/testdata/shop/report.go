package shop

import (
	"fmt"
	"strings"
)

// Report is the sales report: one line per order, then the total of all.
func Report(orders []Order) string {
	var b strings.Builder
	var all int64
	for _, o := range orders {
		t := o.Total()
		all += t
		fmt.Fprintf(&b, "%s  %s  %s\n", o.Date.Format("2006-01-02"), o.ID, Money(t))
	}
	fmt.Fprintf(&b, "Total  %s\n", Money(all))
	return b.String()
}
