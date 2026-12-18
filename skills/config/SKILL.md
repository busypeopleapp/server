---
name: config
description: How runtime configuration is read from environment variables in this Go server, with config.Parse[T](prefix), Config structs with env tags, and newConfig providers. Use when adding or changing a config option, an env var, or a module's config.go.
---

# Configuration

- All runtime config comes from environment variables, read with `config.Parse[T](prefix)` from `pkg/config`, which wraps `caarlos0/env` and adds validation.
- Each module defines its own `Config` struct with `env` tags (plus defaults and validation tags as needed).
- The prefix becomes the env var prefix: `config.Parse[Config]("REST")` reads `REST_*` vars.
- Parsing is a side effect, so it never happens in `New`. Add a small provider and pass the parsed value to `New` (see the `fx-modules` skill):
  ```go
  func newConfig() (Config, error) { return config.Parse[Config]("X") }
  // Module: fx.Provide(newConfig)
  ```
- Document every option in the package README's **Configuration** table (see the `package-readme` skill).
