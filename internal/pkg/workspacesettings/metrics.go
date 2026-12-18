package workspacesettings

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// ChangesMetric are the metrics of the workspace settings changes. See README.md.
// metrics: workspacesettings/changes
/*
ENUM(
total  // counter[key]{50}: Workspace settings changed or reset, by setting key
).
*/
type ChangesMetric string
