package db

import (
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// --- String (pgtype.Text) ---

// FromString converts a string into a [pgtype.Text].
func FromString(str string) pgtype.Text {
	return pgtype.Text{Valid: true, String: str}
}

// FromStringPTR converts a pointer to a string into a [pgtype.Text].
func FromStringPTR(s *string) pgtype.Text {
	var res pgtype.Text
	if s != nil {
		res.Valid = true
		res.String = *s
	}
	return res
}

// ToStringPTR converts [pgtype.Text] to a string pointer.
func ToStringPTR(v pgtype.Text) *string {
	if !v.Valid {
		return nil
	}
	return &v.String
}

// ToString returns the string value of a [pgtype.Text], or "" when the
// column is NULL. Useful when callers want to flatten a nullable text
// column straight into a non-nullable Go string field; for callers
// that need to distinguish "unset" from "empty string", use
// [ToStringPTR] instead.
func ToString(v pgtype.Text) string {
	if !v.Valid {
		return ""
	}
	return v.String
}

// NullString converts a string into a [pgtype.Text].
// If the string is empty, it returns a null [pgtype.Text].
func NullString(s string) pgtype.Text {
	var res pgtype.Text
	if s != "" {
		res.Valid = true
		res.String = s
	}
	return res
}

// --- Bool (pgtype.Bool) ---

// FromBool converts a bool into a [pgtype.Bool].
func FromBool(v bool) pgtype.Bool {
	return pgtype.Bool{Valid: true, Bool: v}
}

// FromBoolPTR converts a pointer to a bool into a [pgtype.Bool].
func FromBoolPTR(b *bool) pgtype.Bool {
	var res pgtype.Bool
	if b != nil {
		res.Valid = true
		res.Bool = *b
	}
	return res
}

// ToBoolPTR converts [pgtype.Bool] to a bool pointer.
func ToBoolPTR(v pgtype.Bool) *bool {
	if !v.Valid {
		return nil
	}
	return &v.Bool
}

// --- Date (pgtype.Date) ---

// FromDate converts a [time.Time] into a [pgtype.Date].
func FromDate(t time.Time) pgtype.Date {
	return pgtype.Date{Valid: true, Time: t}
}

// FromDatePTR converts a pointer to a [time.Time] into a [pgtype.Date].
func FromDatePTR(t *time.Time) pgtype.Date {
	var res pgtype.Date
	if t != nil && !t.IsZero() {
		res.Valid = true
		res.Time = *t
	}
	return res
}

// ToDatePTR converts [pgtype.Date] to a pointer to a [time.Time].
func ToDatePTR(v pgtype.Date) *time.Time {
	if !v.Valid || v.Time.IsZero() {
		return nil
	}
	return &v.Time
}

// --- Float4 (pgtype.Float4) ---

// FromFloat4 converts a float32 into a [pgtype.Float4].
func FromFloat4(v float32) pgtype.Float4 {
	return pgtype.Float4{Valid: true, Float32: v}
}

// FromFloat4PTR converts a pointer to a float32 into a [pgtype.Float4].
func FromFloat4PTR(v *float32) pgtype.Float4 {
	var res pgtype.Float4
	if v != nil {
		res.Valid = true
		res.Float32 = *v
	}
	return res
}

// ToFloat4PTR converts [pgtype.Float4] to a float32 pointer.
func ToFloat4PTR(v pgtype.Float4) *float32 {
	if !v.Valid {
		return nil
	}
	return &v.Float32
}

// --- Float8 (pgtype.Float8) ---

// FromFloat8 converts a float64 into a [pgtype.Float8].
func FromFloat8(v float64) pgtype.Float8 {
	return pgtype.Float8{Valid: true, Float64: v}
}

// FromFloat8PTR converts a pointer to a float64 into a [pgtype.Float8].
func FromFloat8PTR(v *float64) pgtype.Float8 {
	var res pgtype.Float8
	if v != nil {
		res.Valid = true
		res.Float64 = *v
	}
	return res
}

// ToFloat8PTR converts [pgtype.Float8] to a float64 pointer.
func ToFloat8PTR(v pgtype.Float8) *float64 {
	if !v.Valid {
		return nil
	}
	return &v.Float64
}

// --- Int2 (pgtype.Int2) ---

// FromInt2 converts an int16 into a [pgtype.Int2].
func FromInt2(v int16) pgtype.Int2 {
	return pgtype.Int2{Valid: true, Int16: v}
}

// FromInt2PTR converts a pointer to an int16 into a [pgtype.Int2].
func FromInt2PTR(v *int16) pgtype.Int2 {
	var res pgtype.Int2
	if v != nil {
		res.Valid = true
		res.Int16 = *v
	}
	return res
}

// ToInt2PTR converts [pgtype.Int2] to an int16 pointer.
func ToInt2PTR(v pgtype.Int2) *int16 {
	if !v.Valid {
		return nil
	}
	return &v.Int16
}

// --- Int4 (pgtype.Int4) ---

// FromInt4 converts an int32 into a [pgtype.Int4].
func FromInt4(v int32) pgtype.Int4 {
	return pgtype.Int4{Valid: true, Int32: v}
}

// FromInt4PTR converts a pointer to an integer into a [pgtype.Int4].
func FromInt4PTR[T int8 | int16 | int32](v *T) pgtype.Int4 {
	var res pgtype.Int4
	if v != nil {
		res.Valid = true
		res.Int32 = int32(*v)
	}
	return res
}

// ToInt4PTR converts [pgtype.Int4] to an int32 pointer.
func ToInt4PTR(v pgtype.Int4) *int32 {
	if !v.Valid {
		return nil
	}
	return &v.Int32
}

// --- Int8 (pgtype.Int8) ---

// FromInt8 converts an int64 into a [pgtype.Int8].
func FromInt8(v int64) pgtype.Int8 {
	return pgtype.Int8{Valid: true, Int64: v}
}

// FromInt8PTR converts a pointer to an int64 into a [pgtype.Int8].
func FromInt8PTR(v *int64) pgtype.Int8 {
	var res pgtype.Int8
	if v != nil {
		res.Valid = true
		res.Int64 = *v
	}
	return res
}

// ToInt8PTR converts [pgtype.Int8] to an int64 pointer.
func ToInt8PTR(v pgtype.Int8) *int64 {
	if !v.Valid {
		return nil
	}
	return &v.Int64
}

// --- Time (pgtype.Timestamptz) ---

// FromTime converts a [time.Time] into a [pgtype.Timestamptz].
func FromTime(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Valid: true, Time: t}
}

// FromTimePTR converts a pointer to a [time.Time] into a [pgtype.Timestamptz].
func FromTimePTR(t *time.Time) pgtype.Timestamptz {
	var res pgtype.Timestamptz
	if t != nil && !t.IsZero() {
		res.Valid = true
		res.Time = *t
	}
	return res
}

// ToTimePTR converts [pgtype.Timestamptz] to a pointer to a [time.Time].
func ToTimePTR(v pgtype.Timestamptz) *time.Time {
	if !v.Valid || v.Time.IsZero() {
		return nil
	}
	return &v.Time
}

// --- Map (pgtype.Hstore) ---

// FromDictionary converts a map[string]string into a [pgtype.Hstore].
func FromDictionary(m map[string]string) pgtype.Hstore {
	if m == nil {
		return nil
	}
	res := make(pgtype.Hstore, len(m))
	for k, v := range m {
		res[k] = &v
	}
	return res
}

// ToDictionary converts [pgtype.Hstore] to a map[string]string.
func ToDictionary(v pgtype.Hstore) map[string]string {
	if v == nil {
		return nil
	}
	res := make(map[string]string, len(v))
	for k, v := range v {
		if v != nil {
			res[k] = *v
		}
	}
	return res
}

// FromClock creates a pgtype.Time (a TIME column) from a time of day: the
// duration after midnight, 24h for the end of the day.
func FromClock(d time.Duration) pgtype.Time {
	return pgtype.Time{Microseconds: d.Microseconds(), Valid: true}
}

// ToClock returns the time of day of a pgtype.Time, as the duration after
// midnight; 0 when NULL.
func ToClock(v pgtype.Time) time.Duration {
	if !v.Valid {
		return 0
	}
	return time.Duration(v.Microseconds) * time.Microsecond
}
