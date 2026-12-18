package domains

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// ChecksMetric are the metrics of the daily checks of the verified domains.
// See README.md.
// metrics: domains/checks
/*
ENUM(
total  // counter[result]{3}: Daily checks of the verified domains, by result (found, missing, error)
).
*/
type ChecksMetric string
