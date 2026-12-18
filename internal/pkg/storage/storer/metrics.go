package storer

//go:generate bptool go-enum -t ../../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// OpsMetric are the metrics of the operations on the storage backends,
// and of what they hold. See the README.md of storage.
// metrics: storage/ops
/*
ENUM(
total             // counter[backend,op,result]{50}: Operations on storage backends, by backend (s3, local), operation (put, get, delete, exists) and result: ok or error
duration_seconds  // histogram[backend,op](0.005,0.025,0.1,0.5,2.5,10,30,120){50}: Time an operation takes: a put lasts as long as its body is read
used_bytes        // gaugefunc: Bytes the files stored on all the storages take, as the storages count them; the same on every instance, read it with max()
).
*/
type OpsMetric string
