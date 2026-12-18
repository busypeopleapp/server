package files

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// UploadsMetric are the metrics of the file uploads. See README.md.
// metrics: files/uploads
/*
ENUM(
total       // counter[result]: Uploads, by result: ok, too_large, refused (content not accepted, quota reached, file not awaiting content) or error
size_bytes  // histogram(1024,10240,102400,1048576,5242880,10485760,26214400,52428800,104857600,524288000): Size of the files uploaded
).
*/
type UploadsMetric string

// DownloadsMetric are the metrics of the file downloads. See README.md.
// metrics: files/downloads
/*
ENUM(
total        // counter[kind]: File contents opened for reading, by kind: content (the file) or variant (a rendition)
bytes_total  // counter[kind]: Bytes read from file contents, by kind: content or variant (what a download sent, up to where it stopped)
).
*/
type DownloadsMetric string

// RenditionsMetric are the metrics of the renditions (thumbnails) made of
// uploaded images. See README.md.
// metrics: files/renditions
/*
ENUM(
total             // counter[result]: Renditions, by result: ok, skipped (the image cannot be decoded, is too large or has no source) or error
duration_seconds  // histogram(0.01,0.025,0.05,0.1,0.25,0.5,1,2.5,5,10): Time to render and store a rendition
).
*/
type RenditionsMetric string
