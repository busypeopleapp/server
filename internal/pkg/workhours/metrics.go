package workhours

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// RefusalsMetric are the metrics of what working hours refuse. See README.md.
// metrics: workhours/refusals
/*
ENUM(
total  // counter[feature]: Requests refused outside working hours, by feature: calendar, calls or chat
).
*/
type RefusalsMetric string
