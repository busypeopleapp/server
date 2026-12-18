package e2ee

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// KeysMetric are the metrics of the end-to-end encryption keys and
// devices. See README.md.
// metrics: e2ee/keys
/*
ENUM(
key_packages_uploaded_total  // counter: Key packages uploaded by devices
key_packages_claimed_total   // counter: Key packages claimed, to add devices to groups
device_links_total           // counter[result]: Device links consumed, by result: linked, or not_found (unknown, expired or already used)
backups_total                // counter[op]: Key backups, by operation: stored (set) or restored (an account restored from it)
).
*/
type KeysMetric string
