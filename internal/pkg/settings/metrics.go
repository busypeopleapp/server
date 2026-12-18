package settings

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// ChangesMetric are the metrics of the instance settings changes. See README.md.
// metrics: settings/changes
/*
ENUM(
total  // counter[category]{50}: Settings changed, by settings category
).
*/
type ChangesMetric string
