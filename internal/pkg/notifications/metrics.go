package notifications

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// Metric are the metrics of the notifications. See README.md.
// metrics: notifications/notifications
/*
ENUM(
created_total // counter[kind]: Notifications created, by kind; counted when written, so one whose transaction rolls back still counts
digests_sent_total // counter[mode]: Email digests of unread notifications queued, by mode: batched or daily
).
*/
type Metric string
