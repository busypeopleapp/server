package adminlogs

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// EntriesMetric are the metrics of the admin log. See README.md.
// metrics: adminlogs/entries
/*
ENUM(
total          // counter[action,subject_type]{200}: Admin log entries recorded, by action and subject type; counted when written, so an entry whose transaction rolls back still counts
cleaned_total  // counter: Admin log entries deleted by the retention cleanup
).
*/
type EntriesMetric string
