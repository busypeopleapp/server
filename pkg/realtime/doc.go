// Package realtime is the Go client of BusyPeople's realtime socket for a
// member's session: what the desktop, mobile and command line apps open to
// get live events (chat, project, document, calendar events, presence,
// notifications...).
//
// A [Socket] gets a single-use ticket through the [TicketFunc] it is given
// (POST /realtime/tickets, with the session's token), opens
// GET /realtime?ticket=..., and keeps it open: it answers the server's
// pings, reconnects with a backoff when the connection drops, and stops
// when the session ends ([SessionEndedError]) or the server runs without
// realtime ([ErrNoRealtime]).
//
// The socket keeps a cursor, the last change handled: on a reconnection, the
// server sends the changes since again (catch-up), then
// [Socket.OnReady] runs, telling whether some are missing and the app must
// read back through the REST API what it shows. Chat events, presence and
// typing are not caught up on. The chats followed with [Socket.Watch] are
// followed again on each connection.
//
// Native apps' sessions (their client kind declared with X-BusyPeople-Client
// at sign-in: cli, desktop, android, iphone or ipad) need no Origin header;
// see the server's realtime resource.
package realtime
