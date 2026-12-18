# metrics

The Prometheus metrics of the server. Packages declare theirs in a go-enum block; `make generate` turns each into a typed handle, registered when the package loads. The [exporter](exporter/README.md) serves them, with the standard ones (Go runtime, process, database pools), on a listen address of its own.

## Names

Our metrics are named `bp_<package>_<category>_<name>`, for example `bp_rest_requests_total`. When the instance setting `metrics.prefix` is set (e.g. `toto`), they are served as `toto_bp_...`; the prefix is added when Prometheus reads them, so changing it needs no restart. Standard metrics (`go_*`, `process_*`, `pgxpool_*`) keep their names.

| Part       | Rule                                                                                                                                                    |
|------------|---------------------------------------------------------------------------------------------------------------------------------------------------------|
| `package`  | `[a-z][a-z0-9_]*`, the Go package's short name (`rest`, `chats`, `calendars`)                                                                           |
| `category` | `[a-z][a-z0-9_]*`, a family of metrics of the package (`requests`, `errors`); one declaration each                                                      |
| `name`     | `[a-z][a-z0-9_]*`; a counter's ends in `total` (`total`, `sent_total`), a duration's unit is seconds, a size's bytes (`duration_seconds`, `size_bytes`) |

## Declaring metrics

In the package, one enum type per category, in a `metrics.go` file:

```go
//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// RequestsMetric are the metrics of the REST requests.
// metrics: rest/requests
/*
ENUM(
total             // counter[method,route,status:int]: Requests answered, by method, route template and HTTP status
duration_seconds  // histogram[method,route](0.005,0.025,0.1,0.5,2.5,10): Time to answer a request
in_flight         // gauge: Requests being answered
).
*/
type RequestsMetric string
```

- **The doc comment** names the package and the category in a line of its own: `// metrics: <package>/<category>`. Without it, `make generate` fails.
- **`-t`** is the path of [`metrics_template.tpl`](metrics_template.tpl) from the package's directory.
- **The block ends with `).`**, as the linter wants comments to end with a period.
- **Each value is a metric**, its comment its declaration:

  ```
  name // type[labels](buckets){max series}: English help
  ```

  | Part            | Meaning                                                                                                                      |
  |-----------------|------------------------------------------------------------------------------------------------------------------------------|
  | `type`          | `counter` (only goes up), `gauge` (up and down), `histogram` (observations in buckets: durations, sizes), `gaugefunc` (a gauge computed when read, without labels) |
  | `[labels]`      | Optional label names, comma-separated, in the order handles take them. `name` is a string; `name:int` and `name:bool` are typed, formatted by the handle |
  | `(buckets)`     | Optional, histograms only: the buckets' upper bounds, increasing. Prometheus's default ones without them                     |
  | `{max series}`  | Optional: the most label combinations kept, 100 by default (see [Labels](#labels))                                           |
  | `help`          | Required, in English: Prometheus help is not translated                                                                      |

  Summaries are not offered: their quantiles cannot be added up across instances, while Prometheus computes any quantile from histograms.

`make generate` refuses a malformed declaration (unknown type, labels of unknown type, buckets on another type than a histogram, labels on a `gaugefunc`, no help, no `metrics:` line) with the metric's name. Registration, when the package loads, panics on the rest: a counter not ending in `total`, a reserved or repeated label (`le`, `quantile`, `job`, `instance`), buckets not increasing, a category or a metric declared twice.

## Generated handles

`make generate` writes `metrics.enum.go` (never committed): the category, registered when the package loads, and one handle per metric, named after the category and the metric (`RequestsTotal`, `RequestsDurationSeconds`):

| Type        | Methods                                                                                                |
|-------------|--------------------------------------------------------------------------------------------------------|
| `counter`   | `Inc(labels...)`, `Add(v, labels...)` (v not negative)                                                     |
| `gauge`     | `Inc(labels...)`, `Dec(labels...)`, `Add(v, labels...)`, `Set(v, labels...)`                                   |
| `histogram` | `Observe(v, labels...)`; `Since(start, labels...)` (seconds since `start`) when its name ends in `seconds` |
| `gaugefunc` | `Use(fn)`: how the value is computed when read, 0 until set                                            |

Label parameters are named after the labels, in their order (`type` and other Go keywords get a `Label` suffix: `typeLabel`):

```go
start := time.Now()
rest.RequestsInFlight.Inc()
defer rest.RequestsInFlight.Dec()
// ...
rest.RequestsTotal.Inc(r.Method, "/calendars/{id}/events", 200)
rest.RequestsDurationSeconds.Since(start, r.Method, "/calendars/{id}/events")
```

The [example package](example/metrics.go) declares one of each.

## Labels

Each label combination is a time series Prometheus keeps: label values must come from a small, known set (methods, route templates, statuses, error types, enum values).

- **Never identifiers.** No user, workspace or object IDs, no emails, no tokens, no raw paths (`/calendars/019e.../events`): use route templates (`/calendars/{id}/events`) and enums. A value that looks like one is refused: a UUID (and so an `IDV7`), an email address, a number of 7 digits or more, a token-like run of 24 letters, digits, `_` or `-`, or anything longer than 64 characters. It is counted as `rejected`, logged once per metric and label; in tests (or with `SetStrict(true)`), it panics, so it fails before it ships.
- **A bounded number of combinations.** Past a metric's limit (100 by default, `{n}` in its declaration), new combinations are counted as `other` for every label, logged once.

## Several instances

Each API server and SFU serves its own metrics: Prometheus scrapes them all, and adds them up (`sum by ...`). A gauge every instance computes from the database (a count of workspaces, say) is the same on each: read it with `max()`, not `sum()`.

## API

| Function                                              | Description                                                                                                                                   |
|-------------------------------------------------------|-----------------------------------------------------------------------------------------------------------------------------------------------|
| `RegisterPackage(name) *Package`                      | Declares a package; again, the same one                                                                                                       |
| `(*Package) RegisterCategory(name) *Category`         | Declares a category; twice panics                                                                                                             |
| `(*Category) Counter/Gauge/Histogram/GaugeFunc(Spec)` | Declares and registers a metric (what generated code calls)                                                                                   |
| `Gatherer(prefix)`                                    | Every metric, ours prefixed: what the exporter serves                                                                                         |
| `SetLogger(logger)`                                   | Where refused label values are logged                                                                                                         |
| `SetStrict(on)`                                       | Whether refused label values panic (on in tests)                                                                                              |
| `NewCache(what, logger, load)`, `(*Cache) Get()`      | Serves what a `gaugefunc` reads from a shared store: once a second at most (failed reads included), 2 s timeout, the last value when it fails |

## Dependencies

| Dependency                                                       | Use                               |
|------------------------------------------------------------------|-----------------------------------|
| [Prometheus client](https://github.com/prometheus/client_golang) | Registry, metric types, gathering |
| `*zap.Logger`                                                    | Refused label values              |
