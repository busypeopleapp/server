package slicesteroid

// Intersection returns the elements present in both `a` and `b`, in the
// order of their first appearance in `a`, with duplicates removed.
// Returns nil when either input is empty.
//
// The ordering follows `a` rather than `b` so callers can preserve the
// "primary" input's iteration order (e.g. when `a` is the user-supplied
// list and `b` is a server-side reference set).
//
// For deterministic output across runs, callers that need a specific
// order (e.g. sorted) should sort the result explicitly — Intersection
// is constrained to `comparable`, which does not imply ordering.
func Intersection[T comparable](a, b []T) []T {
	if len(a) == 0 || len(b) == 0 {
		return nil
	}
	bSet := make(map[T]struct{}, len(b))
	for _, v := range b {
		bSet[v] = struct{}{}
	}
	out := make([]T, 0, min(len(a), len(b)))
	seen := make(map[T]struct{}, len(a))
	for _, v := range a {
		if _, inB := bSet[v]; !inB {
			continue
		}
		if _, dup := seen[v]; dup {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
