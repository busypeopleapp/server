package health

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// ChecksMetric are the metrics of the health checks, set each time they run.
// metrics: health/checks
/*
ENUM(
status            // gauge[check]{50}: Health of each check when it last ran: 0 green, 1 yellow, 2 red
duration_seconds  // histogram[check](0.001,0.005,0.025,0.1,0.5,2,5){50}: Time a check takes
).
*/
type ChecksMetric string
