package exports

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// Metric are the metrics of the exports of members' data. See README.md.
// metrics: exports/exports
/*
ENUM(
requested_total        // counter: Exports of a member's data started
ready_total            // counter: Archives built
attempt_failures_total // counter: Archive builds that failed, retried by the next run until the attempts run out
failed_total           // counter: Exports given up after their last attempt
deleted_total          // counter: Archives deleted once expired, and failed exports deleted
).
*/
type Metric string
