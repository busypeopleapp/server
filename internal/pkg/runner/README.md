# runner

Runs the servers ([`cmd/server`](../../../cmd/server/README.md), [`cmd/sfu`](../../../cmd/sfu/README.md), [`cmd/turn`](../../../cmd/turn/README.md)) until they are asked to stop, then stops them.

`Run(app)` starts an fx app, waits for its end, runs its stop hooks, and returns the code to exit with:

| What happens                        | Exit code                                      |
|-------------------------------------|------------------------------------------------|
| SIGINT or SIGTERM, once started     | 0, after the stop hooks                        |
| SIGINT or SIGTERM, during the start | 0, the start is abandoned, without stop hooks  |
| `fx.Shutdowner`                     | The one it gives, after the stop hooks         |
| The stop fails, or takes too long   | The same, with an error                        |
| A second signal, during the stop    | 1 at once, with an error                       |
| The start fails                     | 1, with an error                               |

Use it rather than `app.Start` then `app.Wait`: fx only takes the signals in `Wait`, so a server stopped while starting, when it may already accept connections, would be killed by the signal.

Do not use it for a command that does its work in its start hooks and then ends (`server init`, `cmd/seed`): stopped halfway, it must not exit with 0 as if it had finished.

## Stopping

The servers have 8 s to stop (`StopTimeout`, given to `fx.StopTimeout`), less than the 10 s Docker waits by default before it kills a container. The hooks run one after the other, the last started first, and share that time: one that may wait needs a limit of its own, or those after it do not run. The API server stops in this order:

1. The [broker](../broker/README.md#stopping) handles no more messages (2 s at most).
2. The [REST server](../rest/README.md#server) finishes the requests in progress (4 s at most), with `ShutdownHTTP`.
3. The other modules stop their sockets and background jobs, then the broker, the cache and the database close.
