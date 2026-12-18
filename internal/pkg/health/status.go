//go:generate bptool go-enum --output-suffix=.enum --marshal --values --no-iota
package health

// Status is the health of a check, or of the whole server.
/*
ENUM(
green	// Everything works
yellow	// Something does not work, but the server still serves its requests
red		// The server cannot serve its requests
).
*/
type Status string

// Severity is the rank of the status: 0 for green, 1 for yellow, 2 for red.
// An unknown status counts as red.
func (s Status) Severity() int {
	if v, ok := severities[s]; ok {
		return v
	}
	return severities[StatusRed]
}

// Worst returns the worst of the statuses, green when there is none.
func Worst(statuses ...Status) Status {
	worst := StatusGreen
	for _, s := range statuses {
		if s.Severity() > worst.Severity() {
			worst = s
		}
	}
	if !worst.IsValid() {
		return StatusRed
	}
	return worst
}

// severities orders the statuses, from the best to the worst.
//
//nolint:gochecknoglobals // A constant lookup table.
var severities = map[Status]int{
	StatusGreen:  0,
	StatusYellow: 1,
	StatusRed:    2,
}
