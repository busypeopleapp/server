package callcontrol

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// ChannelMetric are the metrics of a node's connection to the API. See
// README.md.
// metrics: callcontrol/channel
/*
ENUM(
connected       // gauge: 1 while this node is connected to the API, 0 otherwise
events_waiting  // gauge: Events the API has not acknowledged yet
resent_total    // counter: Events sent again after a reconnection
dropped_total   // counter: Events dropped as too many were waiting
).
*/
type ChannelMetric string
