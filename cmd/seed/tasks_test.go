package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/pkg/types"
)

func Test_pickOne_DrawsFromSlice(t *testing.T) {
	// Every draw must land in the source slice — covers the
	// `IntRange(0, len-1)` bounds.
	ids := []types.IDV7{
		types.NewIDV7Random(),
		types.NewIDV7Random(),
		types.NewIDV7Random(),
	}
	seen := map[types.IDV7]bool{}
	for range 500 {
		got := pickOne(ids)
		assert.Contains(t, ids, got)
		seen[got] = true
	}
	// 500 draws over 3 elements: every element should be picked at
	// least once. This is the property check that catches an "always
	// picks index 0" regression.
	assert.Len(t, seen, len(ids))
}

func Test_pickOne_SingleElement(t *testing.T) {
	id := types.NewIDV7Random()
	got := pickOne([]types.IDV7{id})
	assert.Equal(t, id, got)
}

func Test_randomRecentPast_AlwaysInLast30Days(t *testing.T) {
	// completed_at / archived_at must land in [now-30d, now]. We
	// sample heavily because a tiny boundary bug would only show up
	// occasionally — many draws make the check sensitive.
	now := time.Now().UTC()
	earliest := now.Add(-30 * 24 * time.Hour).Add(-time.Hour) // 1h tolerance below
	for range 1000 {
		ts := randomRecentPast()
		assert.False(t, ts.After(now.Add(time.Second)),
			"randomRecentPast must not exceed now (got %s)", ts)
		assert.False(t, ts.Before(earliest),
			"randomRecentPast must not predate now-30d (got %s)", ts)
	}
}
