package shop

import (
	"encoding/csv"
	"strconv"
	"strings"
)

// ExportCSV writes one row for each order line.
func ExportCSV(orders []Order) (string, error) {
	var b strings.Builder
	w := csv.NewWriter(&b)
	w.Write([]string{"order", "item", "price", "qty"})
	for _, o := range orders {
		for _, l := range o.Lines {
			w.Write([]string{o.ID, l.Item, strconv.FormatFloat(l.Price, 'f', 2, 64), strconv.Itoa(l.Qty)})
		}
	}
	w.Flush()
	return b.String(), w.Error()
}
