package oauthserver

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// RequestsMetric are the metrics of the OAuth endpoints. See README.md.
// metrics: oauthserver/requests
/*
ENUM(
total  // counter[endpoint,status:int]: Requests to the OAuth endpoints, by endpoint (metadata, resource_metadata, authorize, token, register, unknown) and HTTP status
).
*/
type RequestsMetric string
