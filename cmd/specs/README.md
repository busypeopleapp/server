# specs

Writes the REST API's OpenAPI document without running the server. Wired into `make api-client`, which generates the [Go client](../../pkg/api/README.md) from it.

## Overview

The document `/specs` serves is built from the routes the resources register on the [REST server](../../internal/pkg/rest/README.md). `specs` builds the server's dependency graph with fx, which registers every route, but never starts it: no hook runs, so nothing connects to the database, the cache, the broker, the storages or the network.

The environment is cleared first and replaced by placeholders (a settings key, public URLs): the document never depends on the machine it is written on. Its `info.version` is `routes` and its only server `https://busypeople.example`, so that it changes only when a route, an input or an output does, not at each release.

## Usage

```bash
go run ./cmd/specs -o pkg/api/openapi.yaml   # or to standard output without -o
```

It needs the server's generated code (`make generate`).
