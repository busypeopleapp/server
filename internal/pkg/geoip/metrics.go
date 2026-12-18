package geoip

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// DatabaseMetric are the metrics of the GeoIP database. See README.md.
// metrics: geoip/database
/*
ENUM(
updates_total          // counter[source,result]: Database update checks, by source (geoacumen or maxmind) and result: updated, unchanged, http_error, rate_limited, invalid or storage_error
last_success_seconds   // gauge: Unix time of the last update check that succeeded (updated or unchanged), on the instance that ran it
loaded                 // gauge[source]: 1 for the source of the database loaded on this instance (geoacumen or maxmind), 0 for the other
).
*/
type DatabaseMetric string
