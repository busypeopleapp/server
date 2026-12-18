package caldav

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// RequestsMetric are the metrics of the CalDAV requests, which the REST
// metrics do not measure: CalDAV is served before the REST router. See
// README.md.
// metrics: caldav/requests
/*
ENUM(
total                     // counter[method,status:int]: CalDAV requests answered, by method (OPTIONS, GET, HEAD, PROPFIND, REPORT, other) and HTTP status
duration_seconds          // histogram[method](0.005,0.025,0.1,0.5,2.5,10): Time to answer a CalDAV request
sign_in_failures_total    // counter: Sign-ins refused for a wrong email or app password
syncs_total               // counter[result]: Sync-collection reports, by result: full (everything), incremental (changes since a token) or invalid_token
).
*/
type RequestsMetric string
