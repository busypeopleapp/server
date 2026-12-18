package sfu

import "net/http"

// SFU is the embedded SFU: it serves its signaling sockets.
type SFU interface {
	Handler() http.Handler
}
