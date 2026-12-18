# middlewares/requestid

HTTP middleware that assigns a unique identifier to each request and propagates it through context and response headers.

## Overview

The `requestid` middleware ensures every request has a unique `X-Request-ID`. If the client provides a valid ID in the request header, it is reused; otherwise a new random UUIDV7 is generated. The ID is stored in the request context and echoed back in the response header.

This enables end-to-end request tracing across services and log correlation.

## Header

| Header         | Direction        | Description                              |
|----------------|------------------|------------------------------------------|
| `X-Request-ID` | Request/Response | Unique request identifier (UUIDV7)       |

## Behavior

| Scenario                      | Result                         |
|-------------------------------|--------------------------------|
| No `X-Request-ID` header      | Generate a new random UUIDV7   |
| Valid `X-Request-ID` provided  | Reuse the provided ID          |
| Invalid `X-Request-ID` value   | Generate a new random UUIDV7   |

## Context accessors

| Function | Return type  | Description                                                              |
|----------|--------------|--------------------------------------------------------------------------|
| `Has`    | `bool`       | Whether the context contains a request ID                                |
| `Get`    | `types.IDV7` | Returns the request ID; generates a random one if missing                |

`Get` accepts an optional `zeroIfMissing` parameter. When `true`, it returns a zero `IDV7` instead of generating a random one if no request ID is present in the context.
