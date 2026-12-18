package types_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/pkg/types"
)

func TestNewNullV7(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		s := "550e8400-e29b-71d4-a716-446655440000"
		n, err := types.NewNullIDV7(new(s))
		require.NoError(t, err)
		assert.True(t, n.Valid)
		assert.False(t, n.Zero())
		assert.Equal(t, s, n.String())

		n2, err := types.NewNullIDV7(nil)
		require.NoError(t, err)
		assert.False(t, n2.Valid)
		assert.True(t, n2.Zero())
		assert.Empty(t, n2.String())

		n3, err := types.NewNullIDV7(new(""))
		require.NoError(t, err)
		assert.False(t, n3.Valid)
		assert.True(t, n3.Zero())
		assert.Empty(t, n3.String())
	})

	t.Run("invalid uuid v7", func(t *testing.T) {
		s := "550400-e29b-71d4-a716-446655440000"
		n, err := types.NewNullIDV7(new(s))
		require.ErrorContains(t, err, "invalid UUID format")
		assert.False(t, n.Valid)
		assert.True(t, n.Zero())
		assert.Empty(t, n.String())
	})

	t.Run("invalid version", func(t *testing.T) {
		s := "550e8400-e29b-11d4-a716-446655440000"
		n, err := types.NewNullIDV7(new(s))
		require.ErrorContains(t, err, "invalid UUID version: 1")
		assert.False(t, n.Valid)
		assert.True(t, n.Zero())
		assert.Empty(t, n.String())
	})
}

func TestNewNullV7FromV4(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		u, err := types.NewIDV7("550e8400-e29b-71d4-a716-446655440000")
		require.NoError(t, err)
		n := types.NewNullIDV7FromIDV7(&u)
		assert.True(t, n.Valid)
		assert.False(t, n.Zero())
		assert.Equal(t, "550e8400-e29b-71d4-a716-446655440000", n.String())

		n2 := types.NewNullIDV7FromIDV7(nil)
		assert.False(t, n2.Valid)
		assert.True(t, n2.Zero())
		assert.Empty(t, n2.String())

		u3 := types.IDV7{}
		require.NoError(t, err)
		n3 := types.NewNullIDV7FromIDV7(&u3)
		assert.False(t, n3.Valid)
		assert.True(t, n3.Zero())
		assert.Empty(t, n3.String())
	})
}

func TestNewNullV7Random(t *testing.T) {
	v := types.NewNullIDV7Random()
	assert.True(t, v.Valid)
	assert.False(t, v.Zero())
	assert.NotEmpty(t, v.String())
	i, err := uuid.Parse(v.String())
	require.NoError(t, err)
	assert.Equal(t, 7, int(i.Version()))
}

func TestNewNullV7FromOptionalV4(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		u, err := types.NewIDV7("550e8400-e29b-71d4-a716-446655440000")
		require.NoError(t, err)
		n := types.NewNullIDV7FromOptionalIDV7([]types.IDV7{u})
		assert.True(t, n.Valid)
		assert.False(t, n.Zero())
		assert.Equal(t, "550e8400-e29b-71d4-a716-446655440000", n.String())

		n2 := types.NewNullIDV7FromOptionalIDV7([]types.IDV7{})
		assert.False(t, n2.Valid)
		assert.True(t, n2.Zero())
		assert.Empty(t, n2.String())

		u3 := types.IDV7{}
		n3 := types.NewNullIDV7FromOptionalIDV7([]types.IDV7{u3})
		assert.False(t, n3.Valid)
		assert.True(t, n3.Zero())
		assert.Empty(t, n3.String())
	})

	t.Run("nil slice", func(t *testing.T) {
		var slice []types.IDV7
		n := types.NewNullIDV7FromOptionalIDV7(slice)
		assert.False(t, n.Valid)
		assert.True(t, n.Zero())
		assert.Empty(t, n.String())
	})

	t.Run("nil element", func(t *testing.T) {
		n := types.NewNullIDV7FromOptionalIDV7(nil)
		assert.False(t, n.Valid)
		assert.True(t, n.Zero())
		assert.Empty(t, n.String())
	})

	t.Run("multiple elements", func(t *testing.T) {
		u1, err := types.NewIDV7("550e8400-e29b-71d4-a716-446655440000")
		require.NoError(t, err)
		u2, err := types.NewIDV7("550e8400-e29b-71d4-a716-446655440001")
		require.NoError(t, err)
		n := types.NewNullIDV7FromOptionalIDV7([]types.IDV7{u1, u2})
		assert.True(t, n.Valid)
		assert.False(t, n.Zero())
		assert.Equal(t, "550e8400-e29b-71d4-a716-446655440000", n.String())
	})
}

func TestNewNullV7FromUUID(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		u, err := uuid.Parse("550e8400-e29b-71d4-a716-446655440000")
		require.NoError(t, err)
		n, err := types.NewNullIDV7FromUUID(&u)
		require.NoError(t, err)
		assert.True(t, n.Valid)
		assert.False(t, n.Zero())
		assert.Equal(t, "550e8400-e29b-71d4-a716-446655440000", n.String())

		n2, err := types.NewNullIDV7FromUUID(nil)
		require.NoError(t, err)
		assert.False(t, n2.Valid)
		assert.True(t, n2.Zero())
		assert.Empty(t, n2.String())

		n3, err := types.NewNullIDV7FromUUID(new(uuid.Nil))
		require.NoError(t, err)
		assert.False(t, n3.Valid)
		assert.True(t, n3.Zero())
		assert.Empty(t, n3.String())
	})

	t.Run("invalid version", func(t *testing.T) {
		u, err := uuid.Parse("550e8400-e29b-11d4-a716-446655440000")
		require.NoError(t, err)
		n, err := types.NewNullIDV7FromUUID(&u)
		require.ErrorContains(t, err, "invalid UUID version: 1")
		assert.False(t, n.Valid)
		assert.True(t, n.Zero())
		assert.Empty(t, n.String())
	})
}

func TestNewNullV7FromNullUUID(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		u, err := uuid.Parse("550e8400-e29b-71d4-a716-446655440000")
		require.NoError(t, err)
		n := types.NewNullIDV7FromNullUUID(uuid.NullUUID{UUID: u, Valid: true})
		assert.True(t, n.Valid)
		assert.False(t, n.Zero())
		assert.Equal(t, "550e8400-e29b-71d4-a716-446655440000", n.String())

		n2 := types.NewNullIDV7FromNullUUID(uuid.NullUUID{})
		assert.False(t, n2.Valid)
		assert.True(t, n2.Zero())
		assert.Empty(t, n2.String())
	})

	t.Run("invalid version", func(t *testing.T) {
		u, err := uuid.Parse("550e8400-e29b-11d4-a716-446655440000")
		require.NoError(t, err)
		n := types.NewNullIDV7FromNullUUID(uuid.NullUUID{UUID: u, Valid: true})
		assert.False(t, n.Valid)
		assert.True(t, n.Zero())
		assert.Empty(t, n.String())
	})
}

func Test_NullV7_Zero(t *testing.T) {
	var zero types.NullIDV7
	assert.True(t, zero.Zero())

	nonZero, err := types.NewNullIDV7(new("550e8400-e29b-71d4-a716-446655440000"))
	require.NoError(t, err)
	assert.False(t, nonZero.Zero())

	invalid, err := types.NewNullIDV7(new("invalid"))
	require.Error(t, err)
	assert.True(t, invalid.Zero())
}

func Test_NullV7_String(t *testing.T) {
	var zero types.NullIDV7
	assert.Empty(t, zero.String())

	u, err := types.NewNullIDV7(new("550e8400-e29b-71d4-a716-446655440000"))
	require.NoError(t, err)
	assert.Equal(t, "550e8400-e29b-71d4-a716-446655440000", u.String())

	invalid, err := types.NewNullIDV7(new("invalid"))
	require.Error(t, err)
	assert.Empty(t, invalid.String())
}

func Test_NullV7_JSON(t *testing.T) {
	u, errID := types.NewNullIDV7(new("550e8400-e29b-71d4-a716-446655440000"))
	require.NoError(t, errID)

	t.Run("marshal", func(t *testing.T) {
		data, err := u.MarshalJSON()
		require.NoError(t, err)
		assert.Equal(t, `"550e8400-e29b-71d4-a716-446655440000"`, string(data))

		var zero types.NullIDV7
		data, err = zero.MarshalJSON()
		require.NoError(t, err)
		assert.Equal(t, "null", string(data))

		invalid, err := types.NewNullIDV7(new("invalid"))
		require.Error(t, err)
		data, err = invalid.MarshalJSON()
		require.NoError(t, err)
		assert.Equal(t, "null", string(data))
	})

	t.Run("unmarshal", func(t *testing.T) {
		var nu types.NullIDV7
		err := nu.UnmarshalJSON([]byte(`"550e8400-e29b-71d4-a716-446655440000"`))
		require.NoError(t, err)
		assert.True(t, nu.Valid)
		assert.False(t, nu.Zero())
		assert.Equal(t, "550e8400-e29b-71d4-a716-446655440000", nu.String())

		var null types.NullIDV7
		err = null.UnmarshalJSON([]byte("null"))
		require.NoError(t, err)
		assert.False(t, null.Valid)
		assert.True(t, null.Zero())
		assert.Empty(t, null.String())

		var invalid types.NullIDV7
		err = invalid.UnmarshalJSON([]byte(`"invalid"`))
		require.ErrorContains(t, err, "invalid UUID format")
		assert.False(t, invalid.Valid)
		assert.True(t, invalid.Zero())
		assert.Empty(t, invalid.String())

		var invalidVersion types.NullIDV7
		err = invalidVersion.UnmarshalJSON([]byte(`"550e8400-e29b-11d4-a716-446655440000"`))
		require.ErrorContains(t, err, "invalid UUID version: 1")
		assert.False(t, invalidVersion.Valid)
		assert.True(t, invalidVersion.Zero())
		assert.Empty(t, invalidVersion.String())

		var invalidVariant types.NullIDV7
		err = invalidVariant.UnmarshalJSON([]byte(`"550e8400-e29b-41d4-ff16-446655440000"`))
		require.ErrorContains(t, err, "invalid UUID version: variant is not RFC9562")
		assert.False(t, invalidVariant.Valid)
		assert.True(t, invalidVariant.Zero())
		assert.Empty(t, invalidVariant.String())

		var invalidJSON types.NullIDV7
		err = invalidJSON.UnmarshalJSON([]byte(`42`))
		require.ErrorContains(t, err, "cannot unmarshal number into Go value of type string")
		assert.False(t, invalidVariant.Valid)
		assert.True(t, invalidVariant.Zero())
		assert.Empty(t, invalidVariant.String())
	})
}

func Test_NullV7_Valuer(t *testing.T) {
	u, err := types.NewNullIDV7(new("550e8400-e29b-71d4-a716-446655440000"))
	require.NoError(t, err)

	val, err := u.Value()
	require.NoError(t, err)
	assert.Equal(t, "550e8400-e29b-71d4-a716-446655440000", val)

	var zero types.NullIDV7
	val, err = zero.Value()
	require.NoError(t, err)
	assert.Nil(t, val)

	invalid, err := types.NewNullIDV7(new("invalid"))
	require.Error(t, err)
	val, err = invalid.Value()
	require.NoError(t, err)
	assert.Nil(t, val)
}

func Test_NullV7_Scanner(t *testing.T) {
	t.Run(("happy path"), func(t *testing.T) {
		var v types.NullIDV7
		err := v.Scan("550e8400-e29b-71d4-a716-446655440000")
		require.NoError(t, err)
		assert.True(t, v.Valid)
		assert.False(t, v.Zero())
		assert.Equal(t, "550e8400-e29b-71d4-a716-446655440000", v.String())
	})

	t.Run("invalid uuid", func(t *testing.T) {
		var v types.NullIDV7
		err := v.Scan("550e8400-e29b-11d4-a716-446655440000")
		require.ErrorContains(t, err, "invalid UUID version: 1")
		assert.False(t, v.Valid)
		assert.True(t, v.Zero())
		require.Empty(t, v.String())
	})

	t.Run("null value", func(t *testing.T) {
		var v types.NullIDV7
		err := v.Scan(nil)
		require.NoError(t, err)
		assert.False(t, v.Valid)
		assert.True(t, v.Zero())
		require.Empty(t, v.String())
	})

	t.Run("invalid type", func(t *testing.T) {
		var v types.NullIDV7
		err := v.Scan(42)
		require.ErrorContains(t, err, "unable to scan type int into UUID")
		assert.False(t, v.Valid)
		assert.True(t, v.Zero())
		require.Empty(t, v.String())
	})
}
