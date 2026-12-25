package shop

import (
	"fmt"
	"math"
)

// Cents turns a price into whole cents.
func Cents(price float64) int64 {
	return int64(math.Round(price * 100))
}

// Money writes cents as a price: 1234 is "12.34".
func Money(cents int64) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	return fmt.Sprintf("%s%d.%02d", sign, cents/100, cents%100)
}
