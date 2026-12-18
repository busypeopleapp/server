// Package numbers converts integers for REST outputs.
package numbers

// Signed are the signed integer types.
type Signed interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64
}

// Unsignedable are the unsigned integer types.
type Unsignedable interface {
	~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64
}

// Unsigned converts a value that is never negative (a count, a size, a
// number) to an unsigned type; a negative one, which would wrap around,
// is 0.
func Unsigned[U Unsignedable, S Signed](v S) U {
	if v < 0 {
		return 0
	}
	return U(v)
}

// UnsignedPTR is [Unsigned] for an optional value: nil stays nil.
func UnsignedPTR[U Unsignedable, S Signed](v *S) *U {
	if v == nil {
		return nil
	}
	return new(Unsigned[U](*v))
}
