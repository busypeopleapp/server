package types_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/pkg/types"
)

func TestNewV7(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		u, err := types.NewIDV7("550e8400-e29b-71d4-a716-446655440000")
		require.NoError(t, err)
		assert.False(t, u.Zero())
		assert.Equal(t, "550e8400-e29b-71d4-a716-446655440000", u.String())
	})

	t.Run("invalid uuid v7", func(t *testing.T) {
		u, err := types.NewIDV7("550400-e29b-71d4-a716-446655440000")
		require.ErrorContains(t, err, "invalid UUID format")
		assert.True(t, u.Zero())
		require.Equal(t, "00000000-0000-0000-0000-000000000000", u.String())
	})

	t.Run("invalid version", func(t *testing.T) {
		u, err := types.NewIDV7("550e8400-e29b-11d4-a716-446655440000")
		require.ErrorContains(t, err, "invalid UUID version: 1")
		assert.True(t, u.Zero())
		require.Equal(t, "00000000-0000-0000-0000-000000000000", u.String())
	})

	t.Run("invalid variant", func(t *testing.T) {
		u, err := types.NewIDV7("550e8400-e29b-41d4-ff16-446655440000")
		require.ErrorContains(t, err, "invalid UUID version: variant is not RFC9562")
		assert.True(t, u.Zero())
		require.Equal(t, "00000000-0000-0000-0000-000000000000", u.String())
	})
}

func TestNewV7Random(t *testing.T) {
	v := types.NewIDV7Random()
	assert.False(t, v.Zero())
	assert.NotEmpty(t, v.String())
	i, err := uuid.Parse(v.String())
	require.NoError(t, err)
	assert.Equal(t, 7, int(i.Version()))
	assert.Equal(t, uuid.RFC4122, i.Variant())
}

func TestNewV7FromUUID(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		u, err := uuid.Parse("550e8400-e29b-71d4-a716-446655440000")
		require.NoError(t, err)
		v, err := types.NewIDV7FromUUID(u)
		require.NoError(t, err)
		assert.False(t, v.Zero())
		assert.Equal(t, "550e8400-e29b-71d4-a716-446655440000", v.String())
	})

	t.Run("invalid version", func(t *testing.T) {
		u, err := uuid.Parse("550e8400-e29b-11d4-a716-446655440000")
		require.NoError(t, err)
		v, err := types.NewIDV7FromUUID(u)
		require.ErrorContains(t, err, "invalid UUID version: 1")
		assert.True(t, v.Zero())
		require.Equal(t, "00000000-0000-0000-0000-000000000000", v.String())
	})

	t.Run("invalid variant", func(t *testing.T) {
		u, err := uuid.Parse("550e8400-e29b-41d4-ff16-446655440000")
		require.NoError(t, err)
		v, err := types.NewIDV7FromUUID(u)
		require.ErrorContains(t, err, "invalid UUID version: variant is not RFC9562")
		assert.True(t, v.Zero())
		require.Equal(t, "00000000-0000-0000-0000-000000000000", v.String())
	})
}

func Test_V7_Zero(t *testing.T) {
	var zero types.IDV7
	assert.True(t, zero.Zero())

	nonZero, err := types.NewIDV7("550e8400-e29b-71d4-a716-446655440000")
	require.NoError(t, err)
	assert.False(t, nonZero.Zero())
}

func Test_V7_String(t *testing.T) {
	var zero types.IDV7
	assert.Equal(t, "00000000-0000-0000-0000-000000000000", zero.String())

	u, err := types.NewIDV7("550e8400-e29b-71d4-a716-446655440000")
	require.NoError(t, err)
	assert.Equal(t, "550e8400-e29b-71d4-a716-446655440000", u.String())
}

func Test_V7_JSON(t *testing.T) {
	u, errNew := types.NewIDV7("550e8400-e29b-71d4-a716-446655440000")
	require.NoError(t, errNew)

	t.Run("marshal", func(t *testing.T) {
		data, err := u.MarshalJSON()
		require.NoError(t, err)
		assert.Equal(t, `"550e8400-e29b-71d4-a716-446655440000"`, string(data))
	})

	t.Run("unmarshal", func(t *testing.T) {
		var v types.IDV7
		err := v.UnmarshalJSON([]byte(`"550e8400-e29b-71d4-a716-446655440000"`))
		require.NoError(t, err)
		assert.Equal(t, u, v)
	})

	t.Run("unmarshal invalid format", func(t *testing.T) {
		var v types.IDV7
		err := v.UnmarshalJSON([]byte(`550e8400-e29b-71d4-a716-446655440000`))
		require.ErrorContains(t, err, "invalid character")
		assert.True(t, v.Zero())
	})

	t.Run("unmarshal invalid uuid", func(t *testing.T) {
		var v types.IDV7
		err := v.UnmarshalJSON([]byte(`"550e8400-e29b-11d4-a716-446655440000"`))
		require.ErrorContains(t, err, "invalid UUID version: 1")
		assert.True(t, v.Zero())
	})

	t.Run("unmarshal invalid variant", func(t *testing.T) {
		var v types.IDV7
		err := v.UnmarshalJSON([]byte(`"550e8400-e29b-41d4-ff16-446655440000"`))
		require.ErrorContains(t, err, "invalid UUID version: variant is not RFC9562")
		assert.True(t, v.Zero())
	})
}

func Test_V7_Valuer(t *testing.T) {
	t.Run(("happy path"), func(t *testing.T) {
		v := types.NewIDV7Random()
		val, err := v.Value()
		require.NoError(t, err)
		assert.Equal(t, v.String(), val)
	})

	t.Run("zero value", func(t *testing.T) {
		var v types.IDV7
		val, err := v.Value()
		require.NoError(t, err)
		assert.Equal(t, "00000000-0000-0000-0000-000000000000", val)
	})
}

func Test_V7_Scanner(t *testing.T) {
	t.Run(("happy path"), func(t *testing.T) {
		var v types.IDV7
		err := v.Scan("550e8400-e29b-71d4-a716-446655440000")
		require.NoError(t, err)
		assert.False(t, v.Zero())
		assert.Equal(t, "550e8400-e29b-71d4-a716-446655440000", v.String())
	})

	t.Run("invalid uuid", func(t *testing.T) {
		var v types.IDV7
		err := v.Scan("550e8400-e29b-11d4-a716-446655440000")
		require.ErrorContains(t, err, "invalid UUID version: 1")
		assert.True(t, v.Zero())
		require.Equal(t, "00000000-0000-0000-0000-000000000000", v.String())
	})

	t.Run("invalid type", func(t *testing.T) {
		var v types.IDV7
		err := v.Scan(12345)
		require.ErrorContains(t, err, "unable to scan type int into UUID")
		assert.True(t, v.Zero())
		require.Equal(t, "00000000-0000-0000-0000-000000000000", v.String())
	})
}
