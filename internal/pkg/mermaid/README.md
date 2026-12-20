# mermaid

Draws Mermaid diagrams as PNG images with [mermaid-cli](https://github.com/mermaid-js/mermaid-cli) (`mmdc`), for [renders](../renders/README.md): the HTML, PDF and Word exports of documents, and `POST /documents/render`. It is optional, like Gotenberg: without mermaid-cli, `Render` returns `ErrUnavailable` and exports show `Placeholder` instead, an image asking to install it.

## Installing mermaid-cli

mermaid-cli is a Node.js program that draws through a headless Chromium (Puppeteer). The server finds it through the instance setting `mermaid.binary_path` when set, else as `mmdc` in its `PATH`. It is looked up on every export, so installing it needs no restart.

| Where                    | How                                                                                                                                                                                                                                                                                                                            |
|--------------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| macOS (local dev)        | `brew install mermaid-cli`, then the headless Chrome it draws with (see [Troubleshooting](#troubleshooting))                                                                                                                                                                                                                   |
| Linux or Windows (local) | `npm install -g @mermaid-js/mermaid-cli` (Node.js 22.13 or later)                                                                                                                                                                                                                                                              |
| Production               | The server image (`deployments/Dockerfile`) has it: mermaid-cli on Node.js 24, drawing with Debian's Chromium, without its sandbox, its profile in `/tmp`. Elsewhere, `npm install -g @mermaid-js/mermaid-cli` with Chromium's system libraries, then check `mmdc --version` as the server's user or set `mermaid.binary_path` |

Chromium refuses to start as `root` with its sandbox on: run the server as another user. A failed drawing (invalid diagram, Chromium missing, timeout) is logged at info level with the start of mmdc's error output (for a missing browser: "Could not find chrome-headless-shell (ver. ...)"), and the diagram shows its source in the export.

## Troubleshooting

Every diagram fails, and the log reads:

```
mermaid-cli failed  {"error": "exit status 1", "stderr": "Error: Could not find chrome-headless-shell (ver. 156.0.8078.47). ..."}
```

mermaid-cli draws with Puppeteer's headless Chrome, which Homebrew's `mermaid-cli` does not install (an npm install may skip it too). Install the version the error names where Puppeteer looks for it, as the server's user:

```sh
npx @puppeteer/browsers install chrome-headless-shell@156.0.8078.47 --path ~/.cache/puppeteer
```

After a mermaid-cli upgrade the error may name another version: run the command again with it. Check with `echo 'graph TD; A-->B' > /tmp/d.mmd && mmdc -i /tmp/d.mmd -o /tmp/d.png`.

## Handler

| Method   | Description                                                                                                                                                                                                                                                                    |
|----------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `Binary` | The path of mermaid-cli: the setting when set (an executable file), else `mmdc` in `PATH`; `ErrUnavailable` without one                                                                                                                                                        |
| `Render` | Runs `mmdc --input ... --output ....png --backgroundColor <white, or Options.Background> --scale 2`, with `--theme` and `--size` when `Options` gives them, in a temporary directory, 1 minute at most, 2 at once per process; returns the PNG (16 MiB at most) or `ErrRender` |

| Function      | Description                                                                                      |
|---------------|--------------------------------------------------------------------------------------------------|
| `Placeholder` | A PNG image, at `Scale`, of a text on a light grey box (Go Regular font), for diagrams not drawn |

## Settings

| Category  | Key           | Type   | Default | Description                                                                                          |
|-----------|---------------|--------|---------|------------------------------------------------------------------------------------------------------|
| `mermaid` | `binary_path` | string | (empty) | Absolute path of an executable mermaid-cli; empty looks for `mmdc` in `PATH`. Instance admins set it |

## Dependencies

- `Settings`: [`settings`](../settings/README.md), the instance settings.
- `*zap.Logger`: component logger.
