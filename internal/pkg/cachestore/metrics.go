package cachestore

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// OpsMetric are the metrics of the operations on the cache store, and of
// its health. See README.md.
// metrics: cachestore/ops
/*
ENUM(
total             // counter[op,result]: Operations on the store, by operation (get, set, delete, delete_many, exists, ttl, incr, once, list_push, list_pop) and result: hit, miss, ok or error (once: its read of Redis, without the loader); none while the store is offline
duration_seconds  // histogram[op](0.0005,0.001,0.0025,0.005,0.01,0.025,0.05,0.1,0.25,1): Time an operation on the store takes, by operation
up                // gauge: 1 while the store is online (its heartbeat reaches Redis), 0 otherwise
).
*/
type OpsMetric string
