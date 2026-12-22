// fakepi is the fake Pi as a program of its own, for testhub and the Docker
// test. See package fake.
package main

import (
	"os"

	"rigroll/internal/pirun/fakepi/fake"
)

func main() { fake.Main(os.Args[1:]) }
