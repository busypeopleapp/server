package projectevents

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// EventsMetric are the metrics of the live project events. See README.md.
// metrics: projectevents/events
/*
ENUM(
published_total  // counter[type]: Live events published, by event type (project.created, task.updated, board.deleted...); counted when written to the caller's transaction, so a rollback still counts
).
*/
type EventsMetric string
