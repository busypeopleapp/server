package documents

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// VersionsMetric are the metrics of the document versions. See README.md.
// metrics: documents/versions
/*
ENUM(
created_total  // counter: Document versions created, one per save
).
*/
type VersionsMetric string

// ItemsMetric are the metrics of the documents themselves. See
// README.md.
// metrics: documents/documents
/*
ENUM(
created_total   // counter: Pages created
deleted_total   // counter: Documents deleted for good
).
*/
type ItemsMetric string

// FoldersMetric are the metrics of the folders. See README.md.
// metrics: documents/folders
/*
ENUM(
created_total // counter: Folders created
).
*/
type FoldersMetric string
