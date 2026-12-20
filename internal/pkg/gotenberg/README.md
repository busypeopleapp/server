# gotenberg

Converts HTML to PDF, and takes PNG screenshots of HTML for [renders](../renders/README.md), through a [Gotenberg](https://gotenberg.dev) service (headless Chromium). It is optional, like ffmpeg. The service's URL is the `gotenberg.url` instance setting, read on every use like `gotenberg.timeout`, so changing them takes effect without a restart. Without it, `Enabled` is false and `HTMLToPDF` returns `ErrDisabled` (the documents export answers `501 NoPDF`, and `GET /settings/public` says `pdf_enabled: false`). At startup it logs whether PDF exports are enabled (with the service's URL, password masked) or disabled.

The development setup runs one in [`deployments/dev-compose.yaml`](../../../deployments/dev-compose.yaml), at `http://127.0.0.1:52277` (set `gotenberg.url` to it in the instance settings). In production, run the `gotenberg/gotenberg:8` image next to the server and keep it private: Gotenberg has no authentication by default.

## Handler

| Method      | Description                                                                                                                                                                                                           |
|-------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `Enabled`   | Whether the Gotenberg URL setting is set                                                                                                                                                                              |
| `HTMLToPDF` | Posts a standalone HTML page as `index.html` to `/forms/chromium/convert/html`, on A4 or US Letter, 0.6 in margins; returns the PDF (64 MiB at most)                                                                  |
| `HTMLToPNG` | Posts a standalone HTML page to `/forms/chromium/screenshot/html`, on a screen of a given width; returns a PNG of the whole page, however high, on a transparent background where the page sets none (16 MiB at most) |

## Instance settings

| Setting             | Type     | Default | Validation               | Description                                                   |
|---------------------|----------|---------|--------------------------|---------------------------------------------------------------|
| `gotenberg.timeout` | duration | 1 min   | 1 s to 10 min            | Longest conversion; a longer one fails                        |
| `gotenberg.url`     | string   | empty   | empty, or an http(s) URL | Base URL of the Gotenberg service; empty disables PDF exports |

## Health check

`CheckHealth`, registered as the `gotenberg` check of the [readiness](../health/README.md), asks the service for `GET /health`. PDF exports are optional, so it is never red:

| Status   | When                                                   |
|----------|--------------------------------------------------------|
| `green`  | The service answers 200, or `gotenberg.url` is empty   |
| `yellow` | The service does not answer, or answers another status |

## Dependencies

- `Settings` ([settings](../settings/README.md)): reads `gotenberg.url` and `gotenberg.timeout`.
- `*zap.Logger`: component logger.
