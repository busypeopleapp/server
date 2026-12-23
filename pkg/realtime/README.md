# realtime

The Go client of BusyPeople's realtime socket for a member's session: what the desktop, mobile and command line apps open to get live events (chat, project, document and calendar events, presence, notifications...). It is a Go module of its own, `busypeople.tech/server/pkg/realtime`, versioned with the server: each release `vX.Y.Z` of the server is also tagged `pkg/realtime/vX.Y.Z`. Importing it pulls none of the server's dependencies, only the standard library and `github.com/gorilla/websocket`.

```sh
go get busypeople.tech/server/pkg/realtime@v1.2.3
```

The socket, its frames and close codes are the server's [realtime](../../internal/pkg/realtime/README.md) package's; the routes are the [realtime resource](../../internal/pkg/rest/resources/realtime/README.md)'s. An integration's socket is different (its own events, caught up from an event id): [`pkg/integration`](../integration/README.md) streams it.

| Part                                      | Does                                                                       |
|-------------------------------------------|----------------------------------------------------------------------------|
| [Socket](#socket)                         | `realtime.New`, its handlers, and `Run`, which keeps it open               |
| [Tickets](#tickets)                       | The `TicketFunc` that gets each connection's ticket                        |
| [Catch-up](#catch-up)                     | The changes missed are sent again; `OnReady` tells when some are missing   |
| [Frames](#frames)                         | The frame types, and typed readers of the project and document frames      |
| [Tasks and projects](#tasks-and-projects) | `project.event` frames: what changed, read back through the API            |
| [Co-editing](#co-editing)                 | `JoinDocument`, `SetAwareness`, `LeaveDocument`: kept across reconnections |
| [Sending](#sending)                       | `Send`, and the chats followed with `Watch`, again after each reconnection |
| [Presence](#presence)                     | `presence` frames, and `SetIdle`: away on their own when idle everywhere   |
| [Stopping](#stopping)                     | What stops `Run`, and what it retries                                      |
| [Options](#options)                       | TLS, headers, logs, backoff                                                |
| [Releases](#releases)                     | Tagged `pkg/realtime/vX.Y.Z` with the server                               |

## Socket

```go
sock, err := realtime.New("https://api.example.com", tickets,
	realtime.WithHTTPClient(httpClient),
	realtime.WithLogger(logger),
)
if err != nil {
	return err
}
sock.OnConnect(func(ctx context.Context, reconnected bool) {
	if reconnected {
		refreshChats(ctx) // GET /chats/sync: chat events are not sent again
	}
})
sock.OnReady(func(ctx context.Context, r realtime.Ready) {
	if r.Gap {
		refresh(ctx) // read back through the API what the app shows
	}
})
sock.OnFrame(func(ctx context.Context, f realtime.Frame) {
	switch f.Type {
	case "chat.event":
		// f.Workspace, f.Chat, f.Seq, f.Data
	case "presence":
		// ...
	}
})
sock.OnDisconnect(func(err error, retryIn time.Duration) {
	status.Set("reconnecting in " + retryIn.String())
})
return sock.Run(ctx)
```

`New` takes the API's address (`http(s)`; the socket is `ws(s)://<address>/realtime`) and the [ticket function](#tickets). `Run` connects, reads, and reconnects until its context ends or the socket [stops](#stopping). A `Frame` is `{id, type, workspace, chat, seq, data}`, `data` left raw: its type tells how to read it (see the server's [frames](../../internal/pkg/realtime/README.md#sockets)).

`OnFrame` handles the frames one at a time, in the order they came, on one goroutine. A slow handler holds the next frames: past 256 waiting (`WithQueueSize`), the socket stops reading and the server closes it as too slow (`1008`), after which it reconnects.

The socket answers the server's pings (every 25 s), which keep the user online, and drops a connection silent for 60 s (`WithReadTimeout`).

## Tickets

Each connection needs a new single-use ticket, valid 30 s, from `POST /realtime/tickets` with the session's token: the `TicketFunc` gets it. With [`pkg/api`](../api/README.md):

```go
tickets := func(ctx context.Context) (string, error) {
	res, err := client.RealtimeTicketsPostWithResponse(ctx)
	apiErr, _ := errors.AsType[*api.APIError](err)
	switch {
	case errors.Is(err, api.ErrUnauthorized):
		return "", fmt.Errorf("%w: %w", realtime.ErrSessionEnded, err)
	case apiErr != nil && apiErr.Type == "NoRealtime":
		return "", fmt.Errorf("%w: %w", realtime.ErrNoRealtime, err)
	case err != nil:
		return "", err
	}
	return res.JSON201.Ticket, nil
}
```

An error wrapping `ErrSessionEnded` or `ErrNoRealtime` [stops](#stopping) the socket; any other is retried.

Sign the session in with its client kind (`X-BusyPeople-Client: cli/1.2.3`, `desktop/...`, `android/...`, `iphone/...` or `ipad/...`; `api.WithClientName`): the server then opens its socket without an `Origin` header, which the socket does not send. A `web` or `unknown` session's socket needs an allowed Origin, and is refused (`ErrOriginRefused`) without one.

## Catch-up

The socket keeps a cursor: the id of the last change its `OnFrame` handler was given. Each new connection sends it, and the server replays the changes since (see [its rules](../../internal/pkg/realtime/README.md#catch-up)):

1. `OnConnect` runs: `reconnected` is false on the first connection, true on the next ones;
2. `OnFrame` gets the changes missed, in order. Those of the minute before the cursor come again: handling a change twice must be harmless;
3. `OnReady` runs with `{LastEventID, Replayed, Gap}`. With `Gap`, changes are missing (away for longer than the server keeps them, 3 days by default, or more than 2000 changes): the app reads back through the API what it shows;
4. `OnFrame` gets the live frames, those sent during the catch-up first.

Only the frames with an `ID` are replayed. Presence, typing and co-editing are not, nor are chat events: on a reconnection, `GET /chats/sync` tells which chats moved, then `GET /chats/{id}/events` gives a chat's events since the last `seq` the app has.

To catch up after a restart as well, store `LastEventID()` for the user signed in, and give it back with `WithLastEventID`. The first connection without a cursor replays nothing: load what the app shows once `OnReady` ran. A server from before the catch-up never sends the ready frame, so `OnReady` never runs: an app that must support one reads everything back in `OnConnect`.

A `4403` close (removed from a workspace, or a workspace deleted) reconnects at once, with the workspaces left.

## Frames

`Frame*` constants name the frame types a member's socket gets (`FrameChatEvent`, `FrameProjectEvent`, `FrameDocumentEvent`, `FrameDocumentSteps`, `FramePresence`, `FrameNotification`...) and the ones it sends (`FrameHeartbeat`, `FrameChatWatch`, `FrameDocumentJoin`...). The project, document, presence and notifications read frames have typed readers, which check the frame's type:

| Reader                      | Frame                | Gives                                                                                           |
|-----------------------------|----------------------|-------------------------------------------------------------------------------------------------|
| `Frame.ProjectEvent()`      | `project.event`      | `{Type, Project, Data}`; `ProjectEvent.Change()` reads `Data`: `{ID, ParentTask, User, Sprint}` |
| `Frame.DocumentEvent()`     | `document.event`     | `{Type, Data}`, `Data` naming the page or folder and the tree levels that changed               |
| `Frame.DocumentSteps()`     | `document.steps`     | `{Document, Version, ClientID}`: new steps, read through the API                                |
| `Frame.DocumentEditors()`   | `document.editors`   | `{Document, Editors}`: who has the document open                                                |
| `Frame.DocumentAwareness()` | `document.awareness` | `{Document, User, ClientID, State}`: another editor's cursor and selection                      |
| `Frame.Presence()`          | `presence`           | `{User, Status, LastSeen, Auto}`: a member's presence changed                                   |
| `Frame.NotificationsRead()` | `notifications.read` | `{IDs, All}`: the user marked these notifications read, or all of the workspace's               |

The other frames' `Data` is read with `encoding/json`, as the server's [realtime package](../../internal/pkg/realtime/README.md#sockets) describes it.

## Tasks and projects

Every change of a project, its tasks, boards, statuses, milestones, labels, sprints or members reaches the sockets of those who see the project as a `project.event` frame: nothing to join or watch. It carries identifiers only: read the object back through the API.

```go
sock.OnFrame(func(ctx context.Context, f realtime.Frame) {
	if f.Type != realtime.FrameProjectEvent {
		return
	}
	e, err := f.ProjectEvent()
	if err != nil {
		return
	}
	c, _ := e.Change()
	switch e.Type {
	case realtime.TaskCreated, realtime.TaskUpdated:
		reloadTask(ctx, e.Project, c.ID) // GET /projects/{id}/tasks/{task_id}
	case realtime.TaskDeleted:
		dropTask(e.Project, c.ID)
	}
})
```

A task's or a milestone's description is a document of its own: [co-edit](#co-editing) it with its document's id.

## Co-editing

The editors of a document are a room on the server: an editor joins it (`document.join`), sends its cursor and selection (`document.awareness`), which also keeps it there, and leaves (`document.leave`). The server drops an editor silent for 45 s, and forgets a socket's documents when it closes. The socket takes care of both:

- `JoinDocument(ctx, workspace, document, clientID, state)` joins now if the socket is open, and again on each connection; `clientID` tells this editor apart from the user's others (the ProseMirror collab client id), `state` is its cursor and selection (nil for none yet);
- `SetAwareness(ctx, workspace, document, clientID, state)` sends a new cursor and selection, and keeps it;
- every 30 s (`WithKeepalive`), the socket sends the awareness of the documents joined again;
- `LeaveDocument(ctx, workspace, document)` leaves, and stops all that.

The editors are users, not sockets: a document's `document.editors`, `document.awareness` and `document.steps` frames reach every socket of each user editing it, so the socket also gets those of the documents the user opened elsewhere (in the web app, on another device), joined here or not. Keep the frames of the documents joined, and tell the user's other editors apart by their `ClientID`: a frame with yours is your own.

The steps themselves go through the API ([co-editing routes](../../internal/pkg/rest/resources/documents/README.md)): `GET /documents/{id}/collab` to start, `POST /documents/{id}/steps` to push, and, on a `document.steps` frame whose `ClientID` is not yours, `GET /documents/{id}/steps?since=<your version>`. On a reconnection (`OnConnect` with `reconnected`), read the steps you missed the same way: `document.steps` frames sent while the socket was down are lost.

## Sending

`Send` writes a frame to the server (`presence.heartbeat`, `typing`, `document.join`...), within the context's deadline or 10 s (`WithWriteTimeout`); `ErrNotConnected` while no socket is open. Frames are written one at a time.

`Watch(ctx, workspace, chat)` follows a chat the user is not a member of (a public channel's preview: `chat.watch`), now if the socket is open, and again on each connection, since the server forgets a socket's watches when it closes. Past `MaxWatches` (5), the oldest is dropped, as the server does. `Unwatch` stops it.

## Presence

The server sends a `presence` frame each time a member of the workspace changes status (`Frame.Presence()`): `online`, `away`, `dnd` (do not disturb) or `offline`, with `LastSeen` when offline. A change comes once for each workspace the socket shares with that member, each frame with its `Workspace`: presence is per workspace. The socket's pings keep the user online.

`SetIdle(ctx, idle)` tells the server the user is idle here (no input for a few minutes, the screen locked, the app in the background), or back. Once a user is idle on all their devices, the server shows them `away` with `Auto` set, within about 80 s, and `online` again as soon as one says it is active. A socket is active until it says otherwise: the state is kept and sent again on each connection. A status the user chose (`PUT /realtime/presence`) always wins.

## Stopping

| Cause                                                                                                                           | `Run`                                                                                                                                    |
|---------------------------------------------------------------------------------------------------------------------------------|------------------------------------------------------------------------------------------------------------------------------------------|
| Its context ends                                                                                                                | Closes the socket (`1000`) and returns the context's error                                                                               |
| The server closes it with `4401` (session ended)                                                                                | Returns a `*SessionEndedError` with the reason (`signed_out`, `expired`...)                                                              |
| The ticket function returns an error wrapping `ErrSessionEnded`                                                                 | Returns it                                                                                                                               |
| The server runs without realtime (`501`), or the ticket function says so (`ErrNoRealtime`)                                      | Returns it: read the API instead                                                                                                         |
| A refused ticket (`401`: `ErrTicketRefused`), a lost connection, a server stopping (`1001`), too slow (`1008`), any other error | Retries with a backoff from 1 s, doubling up to 5 min, give or take 20%, starting over once a connection lasted a minute (`WithBackoff`) |
| A refused Origin (`403`: `ErrOriginRefused`)                                                                                    | Retries ten times slower: a browser's session, or a server from before native apps' sockets                                              |

`OnDisconnect` runs before each retry, with the error and the delay; not when `Run` stops. `*SessionEndedError` wraps `ErrSessionEnded`. `Run` is called once at a time (`ErrRunning`).

## Options

| Option                      | Does                                                                                                                                                                                                              |
|-----------------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `WithHTTPClient(c)`         | Takes the TLS configuration of the client's `*http.Transport` (a private certificate authority)                                                                                                                   |
| `WithHeader(key, value)`    | A header of the opening request, such as `User-Agent`                                                                                                                                                             |
| `WithLogger(l)`             | Logs connections and disconnections (`*slog.Logger`; none by default)                                                                                                                                             |
| `WithKeepalive(d)`          | How often the documents joined send their awareness again (30 s by default; under 45 s)                                                                                                                           |
| `WithBackoff(Backoff{...})` | The delays between attempts: `First` (1 s), the `Longest` it doubles up to (5 min), `ResetAfter` a connection lasting that long (1 min), `SlowFactor` after a refused Origin (10); a zero field keeps its default |
| `WithReadTimeout(d)`        | How long a connection may stay silent before it is dropped (60 s; above the server's 25 s ping period)                                                                                                            |
| `WithWriteTimeout(d)`       | How long writing a frame may take (10 s)                                                                                                                                                                          |
| `WithHandshakeTimeout(d)`   | How long opening a connection may take (30 s)                                                                                                                                                                     |
| `WithMaxFrameSize(n)`       | The largest frame read, in bytes (8 MiB); a larger one drops the connection                                                                                                                                       |
| `WithLastEventID(id)`       | The cursor the first connection catches up from, kept from `LastEventID()` of an earlier run; `New` fails when it is not an event id                                                                              |
| `WithQueueSize(n)`          | How many frames wait for the `OnFrame` handler before the socket stops reading (256)                                                                                                                              |

The socket goes through the proxy of the environment (`HTTPS_PROXY`...).

## Releases

The release workflow tags `pkg/realtime/vX.Y.Z` with each release of the server (see [CONTRIBUTING.md](../../CONTRIBUTING.md#releases)). `make sdk-lint` and `make sdk-test` check it with the other SDK modules.
