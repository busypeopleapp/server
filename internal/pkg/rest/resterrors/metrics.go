package resterrors

//go:generate bptool go-enum -t ../../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// ErrorsMetric are the metrics of the errors sent to REST clients. See
// README.md.
// metrics: rest/errors
/*
ENUM(
total  // counter[type]{100}: Errors sent to clients, by error type
).
*/
type ErrorsMetric string
