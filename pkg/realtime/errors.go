package realtime

import (
	"errors"
	"fmt"
)

var (
	// ErrSessionEnded is the session ending: the socket stops. A
	// [TicketFunc] returns an error wrapping it when the API refuses the
	// session (401); the server closing the socket for it gives a
	// [*SessionEndedError], which wraps it too.
	ErrSessionEnded = errors.New("the session ended")
	// ErrNoRealtime is the server running without realtime (no cache
	// store, 501): the socket stops, and the app reads the API instead. A
	// [TicketFunc] may return an error wrapping it.
	ErrNoRealtime = errors.New("the server runs without realtime")
	// ErrNotConnected is a frame sent while no socket is open.
	ErrNotConnected = errors.New("the realtime socket is not connected")
	// ErrRunning is [Socket.Run] called while it runs.
	ErrRunning = errors.New("the realtime socket is already running")
	// ErrTicketRefused is the server refusing the ticket (401: unknown,
	// used or expired): the socket tries again with a new one.
	ErrTicketRefused = errors.New("the realtime ticket was refused")
	// ErrOriginRefused is the server refusing the socket's Origin (403): a
	// browser's session, or a server from before native apps opened
	// sockets without one. The socket tries again, slowly.
	ErrOriginRefused = errors.New("the realtime socket's origin was refused")
)

// SessionEndedError is the server closing the socket because its session
// ended (close code 4401). It wraps [ErrSessionEnded].
type SessionEndedError struct {
	// Reason is why: signed_out, ended_elsewhere, password_changed,
	// password_reset, ended_by_admin, account_deactivated or expired.
	Reason string
}

// Error describes the session's end.
func (e *SessionEndedError) Error() string {
	return fmt.Sprintf("the session ended (%s)", e.Reason)
}

// Unwrap gives [ErrSessionEnded].
func (e *SessionEndedError) Unwrap() error {
	return ErrSessionEnded
}
