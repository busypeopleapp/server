package slicesteroid

// Reduce reduces a slice to a single value by applying f to each element
// with an accumulator, starting from initial.
func Reduce[T, U any](s []T, initial U, f func(U, T) U) U {
	acc := initial
	for _, v := range s {
		acc = f(acc, v)
	}
	return acc
}
