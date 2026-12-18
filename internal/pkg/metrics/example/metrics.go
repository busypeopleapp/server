// Package example declares metrics the way packages do, for the tests and
// the README of the metrics package: see metrics.enum.go, which `make
// generate` writes.
package example

//go:generate bptool go-enum -t ../metrics_template.tpl --output-suffix=.enum --no-iota

// RequestsMetric are the metrics of the requests.
// metrics: example/requests
/*
ENUM(
total      // counter[method,route,status:int]: Requests answered, by method, route template and HTTP status
duration_seconds  // histogram[route](0.01,0.1,1){10}: Time to answer a request
in_flight  // gauge: Requests being answered
).
*/
type RequestsMetric string

// PoolMetric are metrics computed when read, and with typed labels.
// metrics: example/pool
/*
ENUM(
size          // gaugefunc: Connections open
errors_total  // counter[type,retried:bool]: Errors, by type and whether they were retried
).
*/
type PoolMetric string
