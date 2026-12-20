# specs

Writes the REST API's OpenAPI document without running the server, in YAML and as compact JSON in the same order. Wired into `make api-client`, which writes both in [`pkg/api`](../../pkg/api/README.md) (which embeds and exports them) and generates the Go client from it.

## Overview

The document `/specs` serves is built from the routes the resources register on the [REST server](../../internal/pkg/rest/README.md). `specs` builds the server's dependency graph with fx, which registers every route, but never starts it: no hook runs, so nothing connects to the database, the cache, the broker, the storages or the network.

The environment is cleared first and replaced by placeholders (a settings key, public URLs): the document never depends on the machine it is written on. Its only server is `https://busypeople.example`. Its `info.version` is the `-version` flag: `make api-client` gives `pkg/api`'s `Version`, so the document changes when a route, an input or an output does, and its version line at each release (the `Release` workflow writes it).

The JSON form is converted from the YAML by [`yamljson`](../../internal/pkg/yamljson/README.md), which keeps the order of every mapping: clients list routes and fields in the document's order.

## Usage

```bash
go run ./cmd/specs -o pkg/api/openapi.yaml -json pkg/api/openapi.json -version v1.2.3
go run ./cmd/specs   # YAML to standard output, info.version "routes"
```

| Flag       | Default   | Does                                                         |
|------------|-----------|--------------------------------------------------------------|
| `-o`       |           | The YAML file to write; standard output when empty           |
| `-json`    |           | Also writes the document as compact JSON, in the same order  |
| `-version` | `routes`  | The document's `info.version`                                |

It needs the server's generated code (`make generate`).
