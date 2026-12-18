package calendars_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/pkg/types"
)

func TestParseRecurrence(t *testing.T) {
	start := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	_, err := calendars.ParseRecurrence("RRULE:FREQ=WEEKLY;BYDAY=MO", start, "Europe/Paris")
	require.NoError(t, err)
	for _, bad := range []string{"", "FREQ=MINUTELY", "FREQ=SOMETIMES", "FREQ=DAILY\nFREQ=DAILY"} {
		_, err = calendars.ParseRecurrence(bad, start, "UTC")
		require.ErrorIs(t, err, calendars.ErrInvalidRecurrence, bad)
	}
	_, err = calendars.ParseRecurrence("FREQ=DAILY", start, "Mars/Olympus")
	require.ErrorIs(t, err, calendars.ErrInvalidEvent)
}

func TestOccurrences(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	require.NoError(t, err)
	// Mondays at 9:00 in Paris, from October 19th: daylight saving time
	// ends on October 25th, the series stays at 9:00 local.
	first := time.Date(2026, 10, 19, 9, 0, 0, 0, paris)
	series := calendars.Event{
		ID: types.NewIDV7Random(), Start: first.UTC(), End: first.Add(time.Hour).UTC(), TimeZone: "Europe/Paris",
		Busy: true, Recurrence: "FREQ=WEEKLY;BYDAY=MO", Title: "Standup",
		ExDates: []time.Time{time.Date(2026, 11, 2, 9, 0, 0, 0, paris).UTC()},
	}
	moved := calendars.Event{
		ID: types.NewIDV7Random(), Parent: new(series.ID),
		RecurrenceID: new(time.Date(2026, 11, 9, 9, 0, 0, 0, paris).UTC()),
		Start:        time.Date(2026, 11, 10, 14, 0, 0, 0, paris).UTC(),
		End:          time.Date(2026, 11, 10, 15, 0, 0, 0, paris).UTC(), TimeZone: "Europe/Paris", Busy: true,
	}
	single := calendars.Event{
		ID: types.NewIDV7Random(), Start: time.Date(2026, 10, 28, 0, 0, 0, 0, time.UTC),
		End: time.Date(2026, 10, 29, 0, 0, 0, 0, time.UTC), AllDay: true,
	}
	from, to := time.Date(2026, 10, 19, 0, 0, 0, 0, paris), time.Date(2026, 11, 17, 0, 0, 0, 0, paris)

	got, err := calendars.Occurrences([]calendars.Event{series, moved, single}, from, to, 100)
	require.NoError(t, err)
	var starts []time.Time
	for _, o := range got {
		starts = append(starts, o.Start.In(paris))
	}
	assert.Equal(t, []time.Time{
		time.Date(2026, 10, 19, 9, 0, 0, 0, paris),
		time.Date(2026, 10, 26, 9, 0, 0, 0, paris), // after the change of time, still 9:00
		time.Date(2026, 10, 28, 1, 0, 0, 0, paris), // the all-day event
		// November 2nd is skipped, November 9th moved to the 10th.
		time.Date(2026, 11, 10, 14, 0, 0, 0, paris),
		time.Date(2026, 11, 16, 9, 0, 0, 0, paris),
	}, starts)
	assert.Equal(t, series.ID, *got[0].Series)
	assert.Equal(t, moved.ID, got[3].Event)
	assert.Equal(t, time.Date(2026, 11, 9, 9, 0, 0, 0, paris).UTC(), got[3].RecurrenceID.UTC())
	assert.True(t, got[2].AllDay)

	limited, err := calendars.Occurrences([]calendars.Event{series}, from, to, 2)
	require.NoError(t, err)
	assert.Len(t, limited, 2)
}

func TestOccurrences_UTC(t *testing.T) {
	paris, errZone := time.LoadLocation("Europe/Paris")
	require.NoError(t, errZone)
	inUTC := func(t *testing.T, list []calendars.Occurrence) {
		t.Helper()
		for _, o := range list {
			assert.Equal(t, time.UTC, o.Start.Location())
			assert.Equal(t, time.UTC, o.End.Location())
			if o.RecurrenceID != nil {
				assert.Equal(t, time.UTC, o.RecurrenceID.Location())
			}
		}
	}
	// Mondays at 9:30 in Paris: daylight saving time ends on October 25th.
	first := time.Date(2026, 10, 19, 9, 30, 0, 0, paris)
	weekly := calendars.Event{
		ID: types.NewIDV7Random(), Start: first.UTC(), End: first.Add(time.Hour).UTC(), TimeZone: "Europe/Paris",
		Recurrence: "FREQ=WEEKLY",
	}

	t.Run("a series keeps its local hour across a change of time, given in UTC", func(t *testing.T) {
		got, err := calendars.Occurrences([]calendars.Event{weekly}, first, first.AddDate(0, 0, 8), 100)
		require.NoError(t, err)
		require.Len(t, got, 2)
		inUTC(t, got)
		for k, start := range []time.Time{
			time.Date(2026, 10, 19, 7, 30, 0, 0, time.UTC), time.Date(2026, 10, 26, 8, 30, 0, 0, time.UTC),
		} {
			assert.Equal(t, start, got[k].Start)
			assert.Equal(t, start.Add(time.Hour), got[k].End)
			assert.Equal(t, start, *got[k].RecurrenceID)
			assert.Equal(t, "09:30", got[k].Start.In(paris).Format("15:04"))
		}
	})

	t.Run("single events, series and changed occurrences sort as text too", func(t *testing.T) {
		second := first.AddDate(0, 0, 7)
		single := calendars.Event{ID: types.NewIDV7Random(), Start: second.Add(-45 * time.Minute).UTC(),
			End: second.UTC(), TimeZone: "Europe/Paris"}
		// As read from the database by a server in another time zone.
		moved := calendars.Event{ID: types.NewIDV7Random(), Parent: &weekly.ID, RecurrenceID: new(first),
			Start: second.Add(time.Hour), End: second.Add(2 * time.Hour), TimeZone: "Europe/Paris"}
		got, err := calendars.Occurrences([]calendars.Event{weekly, moved, single}, first, first.AddDate(0, 0, 8), 100)
		require.NoError(t, err)
		require.Len(t, got, 3)
		inUTC(t, got)
		assert.Equal(t, []types.IDV7{single.ID, weekly.ID, moved.ID},
			[]types.IDV7{got[0].Event, got[1].Event, got[2].Event})
		assert.True(t, slices.IsSortedFunc(got, func(a, b calendars.Occurrence) int {
			return strings.Compare(a.Start.Format(time.RFC3339), b.Start.Format(time.RFC3339))
		}))
		assert.Equal(t, first.UTC(), *got[2].RecurrenceID)
		assert.Equal(t, paris, moved.RecurrenceID.Location(), "the event itself is left alone")
	})

	t.Run("an all-day series keeps its dates", func(t *testing.T) {
		day := time.Date(2026, 10, 24, 0, 0, 0, 0, time.UTC)
		daily := calendars.Event{ID: types.NewIDV7Random(), Start: day, End: day.AddDate(0, 0, 1), TimeZone: "UTC",
			AllDay: true, Recurrence: "FREQ=DAILY;COUNT=3"}
		got, err := calendars.Occurrences([]calendars.Event{daily}, day, day.AddDate(0, 0, 5), 100)
		require.NoError(t, err)
		require.Len(t, got, 3)
		for k, o := range got {
			assert.Equal(t, day.AddDate(0, 0, k), o.Start)
			assert.Equal(t, day.AddDate(0, 0, k+1), o.End)
			assert.Equal(t, day.AddDate(0, 0, k), *o.RecurrenceID)
		}
	})
}
