package workhours_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/workhours"
)

// splitDays works 8:00–12:00 and 14:00–20:00 on weekdays, and until
// midnight on Friday.
const splitDays = `{
	"monday": [{"start": "14:00", "end": "20:00"}, {"start": "08:00", "end": "12:00"}],
	"tuesday": [{"start": "08:00", "end": "12:00"}, {"start": "14:00", "end": "20:00"}],
	"friday": [{"start": "08:00", "end": "24:00"}]
}`

func TestSchedule(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	require.NoError(t, err)
	var s workhours.Schedule
	require.NoError(t, json.Unmarshal([]byte(splitDays), &s))
	require.NoError(t, s.Validate())
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 11, 23+day, hour, minute, 0, 0, paris) }

	t.Run("ranges are read in order, every day written back", func(t *testing.T) {
		assert.Equal(t, []workhours.Range{{Start: 480, End: 720}, {Start: 840, End: 1200}}, s[time.Monday])
		data, encErr := json.Marshal(s)
		require.NoError(t, encErr)
		var back map[string][]map[string]string
		require.NoError(t, json.Unmarshal(data, &back))
		assert.Len(t, back, 7)
		assert.Empty(t, back["sunday"])
		assert.Equal(t, "24:00", back["friday"][0]["end"])
	})

	t.Run("moments in working ranges, in the workspace's time zone", func(t *testing.T) {
		assert.True(t, s.Contains(at(0, 8, 0), paris))
		assert.False(t, s.Contains(at(0, 12, 0), paris), "the lunch break")
		assert.True(t, s.Contains(at(0, 19, 59), paris))
		assert.False(t, s.Contains(at(0, 20, 0), paris))
		assert.False(t, s.Contains(at(2, 10, 0), paris), "Wednesday is not worked")
		assert.True(t, s.Contains(at(4, 23, 30), paris))
		assert.False(t, s.Contains(at(0, 7, 30).In(time.UTC), time.UTC), "read in UTC, 6:30 is not worked")
	})

	t.Run("events within one working range", func(t *testing.T) {
		assert.True(t, s.Fits(at(0, 9, 0), at(0, 12, 0), paris))
		assert.False(t, s.Fits(at(0, 11, 0), at(0, 15, 0), paris), "across the lunch break")
		assert.False(t, s.Fits(at(0, 19, 0), at(0, 21, 0), paris))
		assert.True(t, s.Fits(at(4, 22, 0), at(5, 0, 0), paris), "until midnight on Friday")
	})

	t.Run("bad schedules", func(t *testing.T) {
		for _, bad := range []string{
			`{"monday": [{"start": "08:00", "end": "08:00"}]}`,
			`{"monday": [{"start": "08:00", "end": "12:00"}, {"start": "11:00", "end": "13:00"}]}`,
		} {
			var b workhours.Schedule
			require.NoError(t, json.Unmarshal([]byte(bad), &b))
			require.ErrorIs(t, b.Validate(), workhours.ErrInvalidSchedule, bad)
		}
		for _, bad := range []string{
			`{"funday": []}`, `{"monday": [{"start": "8:00", "end": "12:00"}]}`,
			`{"monday": [{"start": "08:00", "end": "24:30"}]}`,
		} {
			var b workhours.Schedule
			require.ErrorIs(t, json.Unmarshal([]byte(bad), &b), workhours.ErrInvalidSchedule, bad)
		}
	})

	t.Run("the default is Monday to Friday, 8:00 to 20:00", func(t *testing.T) {
		d := workhours.DefaultSchedule()
		assert.Empty(t, d[time.Saturday])
		assert.Equal(t, []workhours.Range{{Start: 480, End: 1200}}, d[time.Friday])
	})
}
