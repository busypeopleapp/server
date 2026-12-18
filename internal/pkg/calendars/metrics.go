package calendars

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// EventsMetric are the metrics of the calendar events. See README.md.
// metrics: calendars/events
/*
ENUM(
created_total  // counter[kind]: Events created, by kind: single or series (with a repeat rule)
updated_total  // counter[scope]: Events changed, by what the change applied to: all (the event or the whole series), one (an occurrence) or following (an occurrence and the next ones)
deleted_total  // counter[scope]: Events deleted, by what the deletion applied to: all, one or following
).
*/
type EventsMetric string

// InvitationsMetric are the metrics of the invitations to events. See
// README.md.
// metrics: calendars/invitations
/*
ENUM(
sent_total      // counter: Invitations sent: attendees newly invited to an event
answered_total  // counter[answer]: Invitations answered, by answer (accepted, declined, tentative)
).
*/
type InvitationsMetric string

// FeedsMetric are the metrics of the iCalendar feeds. See README.md.
// metrics: calendars/feeds
/*
ENUM(
fetches_total          // counter[result]: Feed fetches by token, by result: served, not_found (unknown token, or a feed no longer served) or error
build_duration_seconds  // histogram(0.005,0.025,0.1,0.5,2.5,10): Time to build the iCalendar document of a feed
).
*/
type FeedsMetric string
