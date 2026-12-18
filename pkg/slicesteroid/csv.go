package slicesteroid

import (
	"fmt"
	"strings"
)

// CSV joins the `String()` representation of each element with ", "
// (comma + space). Useful for human-readable error details and log
// fields that list a few identifiers.
//
// The constraint is `fmt.Stringer` so any type that implements it is
// accepted directly — including value types like `types.IDV7` whose
// `String()` method is declared on the value receiver.
func CSV[T fmt.Stringer](s []T) string {
	if len(s) == 0 {
		return ""
	}
	parts := make([]string, len(s))
	for i, v := range s {
		parts[i] = v.String()
	}
	return strings.Join(parts, ", ")
}
