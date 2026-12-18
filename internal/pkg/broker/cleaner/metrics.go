package cleaner

//go:generate bptool go-enum -t ../../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// SweepMetric are the metrics of the outbox retention sweep. See the
// README.md of the broker.
// metrics: broker/cleaner
/*
ENUM(
deleted_total  // counter: Published or fatal outbox messages deleted by the retention sweep
).
*/
type SweepMetric string
