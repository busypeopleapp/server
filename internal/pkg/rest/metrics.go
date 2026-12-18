package rest

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// RequestsMetric are the metrics of the REST requests, the ones served by
// the router: raw prefixes (CalDAV) are measured by their own package. See
// README.md.
// metrics: rest/requests
/*
ENUM(
total             // counter[method,resource,status:int,custom]{500}: Requests answered, by method, resource of the route (unmatched when none), HTTP status and custom name of the route (N/A when it has none)
duration_seconds  // histogram[method,resource,custom](0.005,0.025,0.1,0.5,2.5,10){500}: Time to answer a request
in_flight         // gauge: Requests being answered
).
*/
type RequestsMetric string
