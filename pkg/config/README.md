# config

Environment variable parsing with validation.

## Overview

`config.Parse[T](prefix...)` reads environment variables into a struct using [`caarlos0/env`](https://github.com/caarlos0/env) and validates the result with [`go-playground/validator`](https://github.com/go-playground/validator). It is the standard way to load configuration across all modules.

## Usage

```go
type Config struct {
    Host string `env:"HOST" envDefault:"localhost"`
    Port int    `env:"PORT" envDefault:"8080" validate:"min=1,max=65535"`
}

// Reads HOST, PORT
cfg, err := config.Parse[Config]()

// Reads REST_HOST, REST_PORT
cfg, err := config.Parse[Config]("REST")
```

## Prefix behavior

| Call                          | Reads            |
|-------------------------------|------------------|
| `Parse[T]()`                 | `HOST`, `PORT`   |
| `Parse[T]("app")`            | `APP_HOST`, ...    |
| `Parse[T](" APP ")`          | `APP_HOST`, ...    |
| `Parse[T]("HELLO_")` (avoid) | `HELLO__HOST`, ... |

The prefix is uppercased and trimmed. Do not include a trailing `_` as it would be doubled.

## Errors

| Error             | Cause                                                |
|-------------------|------------------------------------------------------|
| `ErrParsing`      | Missing required env var or type conversion failure  |
| `ErrValidation`   | Struct field fails a `validate` tag rule             |
