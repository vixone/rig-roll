package factory

import "time"

// staleNow is the clock of the rules about old tasks.
var staleNow = time.Now
