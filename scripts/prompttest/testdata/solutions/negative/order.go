package shop

import (
	"fmt"
	"time"
)

// Line is one item on an order.
type Line struct {
	Item  string
	Price float64
	Qty   int
}

// Order is what one customer bought on one day.
type Order struct {
	ID    string
	Date  time.Time
	Lines []Line
}

// Add puts qty of an item on the order.
func (o *Order) Add(item string, price float64, qty int) error {
	if qty <= 0 {
		return fmt.Errorf("quantity must be above 0, not %d", qty)
	}
	if price < 0 {
		return fmt.Errorf("price must not be below 0, not %v", price)
	}
	o.Lines = append(o.Lines, Line{item, price, qty})
	return nil
}

// Refund gives an item back: it adds a line that cancels the item's line.
func (o *Order) Refund(item string) error {
	for _, l := range o.Lines {
		if l.Item == item && l.Price > 0 {
			o.Lines = append(o.Lines, Line{l.Item, -l.Price, l.Qty})
			return nil
		}
	}
	return fmt.Errorf("order %s has no %s to refund", o.ID, item)
}

// Total is what the order costs, in cents.
func (o Order) Total() int64 {
	var total int64
	for _, l := range o.Lines {
		total += Cents(l.Price) * int64(l.Qty)
	}
	return total
}
