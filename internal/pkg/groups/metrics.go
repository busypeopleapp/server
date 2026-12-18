package groups

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// Metric are the metrics of the groups. See README.md.
// metrics: groups/groups
/*
ENUM(
created_total // counter: Groups created
deleted_total // counter: Groups deleted
).
*/
type Metric string
