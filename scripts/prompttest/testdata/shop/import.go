package shop

import (
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"
)

// ImportCSV reads orders back from the rows of a CSV export.
func ImportCSV(text string) ([]Order, error) {
	rows, err := csv.NewReader(strings.NewReader(text)).ReadAll()
	if err != nil {
		return nil, err
	}
	var orders []Order
	at := map[string]int{}
	for n, r := range rows {
		if n == 0 {
			continue
		}
		if len(r) != 4 {
			return nil, fmt.Errorf("row %d has %d fields, not 4", n+1, len(r))
		}
		price, err := strconv.ParseFloat(r[2], 64)
		if err != nil {
			return nil, fmt.Errorf("row %d: %w", n+1, err)
		}
		qty, err := strconv.Atoi(r[3])
		if err != nil {
			return nil, fmt.Errorf("row %d: %w", n+1, err)
		}
		i, ok := at[r[0]]
		if !ok {
			i = len(orders)
			at[r[0]] = i
			orders = append(orders, Order{ID: r[0]})
		}
		orders[i].Lines = append(orders[i].Lines, Line{r[1], price, qty})
	}
	return orders, nil
}
