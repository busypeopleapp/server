package changes

//go:generate bptool go-enum -t ../../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// Metric are the metrics of the live changes stored. See the README.md of
// realtime.
// metrics: realtime/changes
/*
ENUM(
recorded_total   // counter[type]{50}: Live changes stored, by frame type: one per audience (a user, or a whole workspace)
compacted_total  // counter: Stored changes deleted because a later one says the same
expired_total    // counter: Stored changes deleted past their retention
).
*/
type Metric string
