package shop

import "strings"

// Find gives the orders with a line whose item holds query.
func Find(orders []Order, query string) []Order {
	query = strings.ToLower(strings.TrimSpace(query))
	var found []Order
	for _, o := range orders {
		for _, l := range o.Lines {
			if strings.Contains(strings.ToLower(l.Item), query) {
				found = append(found, o)
				break
			}
		}
	}
	return found
}
