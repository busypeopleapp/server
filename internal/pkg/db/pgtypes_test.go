package db_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
)

// --- String ---

func TestFromString(t *testing.T) {
	got := db.FromString("hello")
	assert.Equal(t, pgtype.Text{Valid: true, String: "hello"}, got)
}

func TestFromStringPTR(t *testing.T) {
	t.Run("non-nil", func(t *testing.T) {
		s := "hello"
		got := db.FromStringPTR(&s)
		assert.Equal(t, pgtype.Text{Valid: true, String: "hello"}, got)
	})

	t.Run("nil returns null", func(t *testing.T) {
		got := db.FromStringPTR(nil)
		assert.Equal(t, pgtype.Text{Valid: false}, got)
	})
}

func TestToStringPTR(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		v := pgtype.Text{Valid: true, String: "hello"}
		got := db.ToStringPTR(v)
		assert.NotNil(t, got)
		assert.Equal(t, "hello", *got)
	})

	t.Run("invalid returns nil", func(t *testing.T) {
		v := pgtype.Text{Valid: false}
		got := db.ToStringPTR(v)
		assert.Nil(t, got)
	})
}

func TestToString(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		v := pgtype.Text{Valid: true, String: "hello"}
		assert.Equal(t, "hello", db.ToString(v))
	})

	t.Run("valid empty string", func(t *testing.T) {
		// Distinct from NULL: the column had an explicit empty string.
		// ToString returns "" in both cases — callers that need to
		// distinguish must use ToStringPTR.
		v := pgtype.Text{Valid: true, String: ""}
		assert.Empty(t, db.ToString(v))
	})

	t.Run("invalid returns empty string", func(t *testing.T) {
		v := pgtype.Text{Valid: false}
		assert.Empty(t, db.ToString(v))
	})
}

func TestNullString(t *testing.T) {
	t.Run("non-empty", func(t *testing.T) {
		got := db.NullString("hello")
		assert.Equal(t, pgtype.Text{Valid: true, String: "hello"}, got)
	})

	t.Run("empty returns null", func(t *testing.T) {
		got := db.NullString("")
		assert.Equal(t, pgtype.Text{Valid: false}, got)
	})
}

// --- Bool ---

func TestFromBool(t *testing.T) {
	assert.Equal(t, pgtype.Bool{Valid: true, Bool: true}, db.FromBool(true))
	assert.Equal(t, pgtype.Bool{Valid: true, Bool: false}, db.FromBool(false))
}

func TestFromBoolPTR(t *testing.T) {
	t.Run("non-nil true", func(t *testing.T) {
		v := true
		got := db.FromBoolPTR(&v)
		assert.Equal(t, pgtype.Bool{Valid: true, Bool: true}, got)
	})

	t.Run("non-nil false", func(t *testing.T) {
		v := false
		got := db.FromBoolPTR(&v)
		assert.Equal(t, pgtype.Bool{Valid: true, Bool: false}, got)
	})

	t.Run("nil returns null", func(t *testing.T) {
		got := db.FromBoolPTR(nil)
		assert.Equal(t, pgtype.Bool{Valid: false}, got)
	})
}

func TestToBoolPTR(t *testing.T) {
	t.Run("valid true", func(t *testing.T) {
		v := pgtype.Bool{Valid: true, Bool: true}
		got := db.ToBoolPTR(v)
		assert.NotNil(t, got)
		assert.True(t, *got)
	})

	t.Run("valid false", func(t *testing.T) {
		v := pgtype.Bool{Valid: true, Bool: false}
		got := db.ToBoolPTR(v)
		assert.NotNil(t, got)
		assert.False(t, *got)
	})

	t.Run("invalid returns nil", func(t *testing.T) {
		v := pgtype.Bool{Valid: false}
		got := db.ToBoolPTR(v)
		assert.Nil(t, got)
	})
}

// --- Date ---

func TestFromDate(t *testing.T) {
	d := time.Date(2025, 3, 5, 0, 0, 0, 0, time.UTC)
	got := db.FromDate(d)
	assert.Equal(t, pgtype.Date{Valid: true, Time: d}, got)
}

func TestFromDatePTR(t *testing.T) {
	t.Run("non-nil non-zero", func(t *testing.T) {
		d := time.Date(2025, 3, 5, 0, 0, 0, 0, time.UTC)
		got := db.FromDatePTR(&d)
		assert.True(t, got.Valid)
		assert.Equal(t, d, got.Time)
	})

	t.Run("nil returns null", func(t *testing.T) {
		got := db.FromDatePTR(nil)
		assert.False(t, got.Valid)
	})

	t.Run("zero time returns null", func(t *testing.T) {
		zero := time.Time{}
		got := db.FromDatePTR(&zero)
		assert.False(t, got.Valid)
	})
}

func TestToDatePTR(t *testing.T) {
	t.Run("valid non-zero", func(t *testing.T) {
		d := time.Date(2025, 3, 5, 0, 0, 0, 0, time.UTC)
		v := pgtype.Date{Valid: true, Time: d}
		got := db.ToDatePTR(v)
		assert.NotNil(t, got)
		assert.Equal(t, d, *got)
	})

	t.Run("invalid returns nil", func(t *testing.T) {
		v := pgtype.Date{Valid: false}
		got := db.ToDatePTR(v)
		assert.Nil(t, got)
	})

	t.Run("valid zero time returns nil", func(t *testing.T) {
		v := pgtype.Date{Valid: true, Time: time.Time{}}
		got := db.ToDatePTR(v)
		assert.Nil(t, got)
	})
}

// --- Float4 ---

func TestFromFloat4(t *testing.T) {
	got := db.FromFloat4(3.14)
	assert.Equal(t, pgtype.Float4{Valid: true, Float32: 3.14}, got)
}

func TestFromFloat4PTR(t *testing.T) {
	t.Run("non-nil", func(t *testing.T) {
		v := float32(3.14)
		got := db.FromFloat4PTR(&v)
		assert.Equal(t, pgtype.Float4{Valid: true, Float32: 3.14}, got)
	})

	t.Run("nil returns null", func(t *testing.T) {
		got := db.FromFloat4PTR(nil)
		assert.Equal(t, pgtype.Float4{Valid: false}, got)
	})
}

func TestToFloat4PTR(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		v := pgtype.Float4{Valid: true, Float32: 3.14}
		got := db.ToFloat4PTR(v)
		assert.NotNil(t, got)
		assert.InDelta(t, float32(3.14), *got, 0.001)
	})

	t.Run("invalid returns nil", func(t *testing.T) {
		v := pgtype.Float4{Valid: false}
		got := db.ToFloat4PTR(v)
		assert.Nil(t, got)
	})
}

// --- Float8 ---

func TestFromFloat8(t *testing.T) {
	got := db.FromFloat8(3.14)
	assert.Equal(t, pgtype.Float8{Valid: true, Float64: 3.14}, got)
}

func TestFromFloat8PTR(t *testing.T) {
	t.Run("non-nil", func(t *testing.T) {
		v := float64(3.14)
		got := db.FromFloat8PTR(&v)
		assert.Equal(t, pgtype.Float8{Valid: true, Float64: 3.14}, got)
	})

	t.Run("nil returns null", func(t *testing.T) {
		got := db.FromFloat8PTR(nil)
		assert.Equal(t, pgtype.Float8{Valid: false}, got)
	})
}

func TestToFloat8PTR(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		v := pgtype.Float8{Valid: true, Float64: 3.14}
		got := db.ToFloat8PTR(v)
		assert.NotNil(t, got)
		assert.InDelta(t, float64(3.14), *got, 0.001)
	})

	t.Run("invalid returns nil", func(t *testing.T) {
		v := pgtype.Float8{Valid: false}
		got := db.ToFloat8PTR(v)
		assert.Nil(t, got)
	})
}

// --- Int2 ---

func TestFromInt2(t *testing.T) {
	got := db.FromInt2(42)
	assert.Equal(t, pgtype.Int2{Valid: true, Int16: 42}, got)
}

func TestFromInt2PTR(t *testing.T) {
	t.Run("non-nil", func(t *testing.T) {
		v := int16(42)
		got := db.FromInt2PTR(&v)
		assert.Equal(t, pgtype.Int2{Valid: true, Int16: 42}, got)
	})

	t.Run("nil returns null", func(t *testing.T) {
		got := db.FromInt2PTR(nil)
		assert.Equal(t, pgtype.Int2{Valid: false}, got)
	})
}

func TestToInt2PTR(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		v := pgtype.Int2{Valid: true, Int16: 42}
		got := db.ToInt2PTR(v)
		assert.NotNil(t, got)
		assert.Equal(t, int16(42), *got)
	})

	t.Run("invalid returns nil", func(t *testing.T) {
		v := pgtype.Int2{Valid: false}
		got := db.ToInt2PTR(v)
		assert.Nil(t, got)
	})
}

// --- Int4 ---

func TestFromInt4(t *testing.T) {
	got := db.FromInt4(42)
	assert.Equal(t, pgtype.Int4{Valid: true, Int32: 42}, got)
}

func TestFromInt4PTR(t *testing.T) {
	t.Run("non-nil int32", func(t *testing.T) {
		v := int32(42)
		got := db.FromInt4PTR(&v)
		assert.Equal(t, pgtype.Int4{Valid: true, Int32: 42}, got)
	})

	t.Run("non-nil int16", func(t *testing.T) {
		v := int16(7)
		got := db.FromInt4PTR(&v)
		assert.Equal(t, pgtype.Int4{Valid: true, Int32: 7}, got)
	})

	t.Run("nil returns null", func(t *testing.T) {
		got := db.FromInt4PTR[int32](nil)
		assert.Equal(t, pgtype.Int4{Valid: false}, got)
	})
}

func TestToInt4PTR(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		v := pgtype.Int4{Valid: true, Int32: 42}
		got := db.ToInt4PTR(v)
		assert.NotNil(t, got)
		assert.Equal(t, int32(42), *got)
	})

	t.Run("invalid returns nil", func(t *testing.T) {
		v := pgtype.Int4{Valid: false}
		got := db.ToInt4PTR(v)
		assert.Nil(t, got)
	})
}

// --- Int8 ---

func TestFromInt8(t *testing.T) {
	got := db.FromInt8(42)
	assert.Equal(t, pgtype.Int8{Valid: true, Int64: 42}, got)
}

func TestFromInt8PTR(t *testing.T) {
	t.Run("non-nil", func(t *testing.T) {
		v := int64(42)
		got := db.FromInt8PTR(&v)
		assert.Equal(t, pgtype.Int8{Valid: true, Int64: 42}, got)
	})

	t.Run("nil returns null", func(t *testing.T) {
		got := db.FromInt8PTR(nil)
		assert.Equal(t, pgtype.Int8{Valid: false}, got)
	})
}

func TestToInt8PTR(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		v := pgtype.Int8{Valid: true, Int64: 42}
		got := db.ToInt8PTR(v)
		assert.NotNil(t, got)
		assert.Equal(t, int64(42), *got)
	})

	t.Run("invalid returns nil", func(t *testing.T) {
		v := pgtype.Int8{Valid: false}
		got := db.ToInt8PTR(v)
		assert.Nil(t, got)
	})
}

// --- Time ---

func TestFromTime(t *testing.T) {
	ts := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	got := db.FromTime(ts)
	assert.True(t, got.Valid)
	assert.Equal(t, ts, got.Time)
}

func TestFromTimePTR(t *testing.T) {
	t.Run("non-nil non-zero", func(t *testing.T) {
		ts := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
		got := db.FromTimePTR(&ts)
		assert.True(t, got.Valid)
		assert.Equal(t, ts, got.Time)
	})

	t.Run("nil returns null", func(t *testing.T) {
		got := db.FromTimePTR(nil)
		assert.False(t, got.Valid)
	})

	t.Run("zero time returns null", func(t *testing.T) {
		zero := time.Time{}
		got := db.FromTimePTR(&zero)
		assert.False(t, got.Valid)
	})
}

func TestToTimePTR(t *testing.T) {
	t.Run("valid non-zero", func(t *testing.T) {
		ts := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
		v := pgtype.Timestamptz{Valid: true, Time: ts}
		got := db.ToTimePTR(v)
		assert.NotNil(t, got)
		assert.Equal(t, ts, *got)
	})

	t.Run("invalid returns nil", func(t *testing.T) {
		v := pgtype.Timestamptz{Valid: false}
		got := db.ToTimePTR(v)
		assert.Nil(t, got)
	})

	t.Run("valid zero time returns nil", func(t *testing.T) {
		v := pgtype.Timestamptz{Valid: true, Time: time.Time{}}
		got := db.ToTimePTR(v)
		assert.Nil(t, got)
	})
}

// --- Dictionary ---

func TestFromDictionary(t *testing.T) {
	t.Run("nil returns nil", func(t *testing.T) {
		got := db.FromDictionary(nil)
		assert.Nil(t, got)
	})

	t.Run("with values", func(t *testing.T) {
		m := map[string]string{"key1": "val1", "key2": "val2"}
		got := db.FromDictionary(m)
		require.Len(t, got, 2)
		require.NotNil(t, got["key1"])
		assert.Equal(t, "val1", *got["key1"])
		require.NotNil(t, got["key2"])
		assert.Equal(t, "val2", *got["key2"])
	})

	t.Run("empty map returns empty hstore", func(t *testing.T) {
		got := db.FromDictionary(map[string]string{})
		assert.NotNil(t, got)
		assert.Empty(t, got)
	})
}

func TestToDictionary(t *testing.T) {
	t.Run("nil hstore", func(t *testing.T) {
		got := db.ToDictionary(nil)
		assert.Nil(t, got)
	})

	t.Run("with values", func(t *testing.T) {
		v1 := "val1"
		v2 := "val2"
		h := pgtype.Hstore{"key1": &v1, "key2": &v2}
		got := db.ToDictionary(h)
		assert.Equal(t, map[string]string{"key1": "val1", "key2": "val2"}, got)
	})

	t.Run("with nil value skips entry", func(t *testing.T) {
		v1 := "val1"
		h := pgtype.Hstore{"key1": &v1, "key2": nil}
		got := db.ToDictionary(h)
		assert.Equal(t, map[string]string{"key1": "val1"}, got)
	})
}

// --- Clock ---

func TestClock(t *testing.T) {
	for _, d := range []time.Duration{0, 8*time.Hour + 30*time.Minute, 24 * time.Hour} {
		v := db.FromClock(d)
		require.True(t, v.Valid)
		assert.Equal(t, d, db.ToClock(v))
	}
	assert.Zero(t, db.ToClock(pgtype.Time{}))
}
