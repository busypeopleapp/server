package erasures

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// Metric are the metrics of the erasures of members' data. See
// README.md.
// metrics: erasures/erasures
/*
ENUM(
requested_total  // counter: Erasures of a member's data requested (a request for one already waiting included)
erased_total     // counter: Erasures of a member's data done
failed_total     // counter: Erasure runs that failed for one member, left to the next run
).
*/
type Metric string
