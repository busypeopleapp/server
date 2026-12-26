# resources/licences

Lists the third-party packages the server ships, with their licence texts.

## Overview

The `licences` resource exposes one public endpoint, for the "Licences" page of the apps. It covers the Go modules compiled into the server, the SFU and the TURN server, the Go standard library, and the embedded assets with what the Swagger UI bundles include. The list comes from [`licences`](../../../licences/README.md): it is generated when the server is built, and tells nothing about the instance.

## Endpoints

| Method | Path        | Auth                                                         | Status       | Description                                          |
|--------|-------------|--------------------------------------------------------------|--------------|------------------------------------------------------|
| GET    | `/licences` | [`MaybeAuthenticatedUser`](../../middlewares/auth/README.md) | `200`, `304` | Lists the packages, sorted by name whatever its case |

Anyone can read it, without a session and with an app of any version (`route.WithAnyAppVersion()`), within the usual [rate limit](../../middlewares/ratelimit/README.md) of anonymous requests.

```json
{
  "licences": [
    {
      "name": "github.com/example/module",
      "version": "v1.2.3",
      "licence": "MIT",
      "source": "https://github.com/example/module/tree/v1.2.3",
      "modification": "",
      "text": "MIT License\n\nCopyright (c) ..."
    }
  ]
}
```

| Field          | Description                                                                                           |
|----------------|-------------------------------------------------------------------------------------------------------|
| `name`         | Go module path, npm package name, or name of the asset                                                |
| `version`      | Version shipped; a name can come in several versions, each its own entry                              |
| `licence`      | SPDX expression: an identifier, or several joined with `AND` or `OR`                                  |
| `source`       | URL of the source of this version; empty when unknown                                                 |
| `modification` | What we changed in the package, in English; empty when nothing                                        |
| `text`         | Plain text: the licences, then the `NOTICE` files, and where to get the source for an MPL-2.0 package |

### Caching

The response is prepared once, at start, plain and compressed: about 1 MB, 75 kB with gzip, which the server sends to clients whose `Accept-Encoding` takes it. It carries a weak `ETag` and `Cache-Control: public, no-cache`: browsers keep it, and ask each time whether it changed (`If-None-Match`, answered `304` without a body until the server is updated).

## Dependencies

| Dependency                                    | Description                        |
|-----------------------------------------------|------------------------------------|
| [`licences.All`](../../../licences/README.md) | Packages the binary was built with |
| [`rest.Server`](../../README.md)              | HTTP server for route registration |

## fx integration

```go
fx.New(
    rest.Module,
    licences.Module,
    // ...
)
```

The server does not start when the list was not generated (`licences.ErrNotGenerated`): run `make generate`.
