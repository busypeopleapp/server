package integrationevents

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// ChangesMetric are the metrics of the changes published for
// integrations. See README.md.
// metrics: integrationevents/changes
/*
ENUM(
published_total  // counter[event]: Changes published for the integrations of their workspace, by event (task.updated, message.created...); counted when written to the caller's transaction, so a rollback still counts
skipped_total    // counter[event]: Changes not published, their workspace having no integration
).
*/
type ChangesMetric string
