//go:build !unix

package pitest

// takeSlot is a no-op where files cannot be locked this way.
func takeSlot() (release func()) { return func() {} }

func takeSlotAs(first bool) (release func()) { return func() {} }
