package ratelimit

//go:generate bptool go-enum -t ../../../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// LimitsMetric are the metrics of the rate limiter. See README.md.
// metrics: rest/ratelimit
/*
ENUM(
rejected_total  // counter[user]{2}: Requests rejected for exceeding their rate limit, by user: anonymous or authenticated
).
*/
type LimitsMetric string
