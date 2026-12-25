# runner

Runs the servers ([`cmd/server`](../../../cmd/server/README.md), [`cmd/sfu`](../../../cmd/sfu/README.md), [`cmd/turn`](../../../cmd/turn/README.md)) until they are asked to stop.

`Run(app)` starts an fx app, waits for its end, and returns the code to exit with:

| What happens                                 | Exit code                  |
|----------------------------------------------|----------------------------|
| SIGINT or SIGTERM, once started              | 0                          |
| SIGINT or SIGTERM, during the start          | 0, the start is abandoned  |
| `fx.Shutdowner`                              | The one it gives           |
| The start fails                              | 1, with the error          |

Use it rather than `app.Start` then `app.Wait`: fx only takes the signals in `Wait`, so a server stopped while starting, when it may already accept connections, would be killed by the signal.

Do not use it for a command that does its work in its start hooks and then ends (`server init`, `cmd/seed`): stopped halfway, it must not exit with 0 as if it had finished.
