// Package iplimiter caps how often an IP address opens a WebSocket, for the
// ones served outside the rate limits of the API's routes. See README.md.
package iplimiter

import (
	"net"
	"sync"
	"time"
)

// Limiter counts the attempts of each IP address in fixed windows.
type Limiter struct {
	mu     sync.Mutex
	limit  int
	window time.Duration
	counts map[string]*count
	swept  time.Time
}

// count is what an address did in its current window.
type count struct {
	start time.Time
	n     int
}

// New creates a limiter: up to limit attempts of an address per window.
func New(limit int, window time.Duration) *Limiter {
	return &Limiter{limit: limit, window: window, counts: map[string]*count{}}
}

// Allow counts an attempt, and tells whether it is within the limit. What is
// not an IP address shares one count.
func (l *Limiter) Allow(ip string, now time.Time) bool {
	if parsed := net.ParseIP(ip); parsed == nil {
		ip = ""
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.swept) > l.window {
		for k, c := range l.counts {
			if now.Sub(c.start) >= l.window {
				delete(l.counts, k)
			}
		}
		l.swept = now
	}
	c := l.counts[ip]
	if c == nil || now.Sub(c.start) >= l.window {
		l.counts[ip] = &count{start: now, n: 1}
		return true
	}
	c.n++
	return c.n <= l.limit
}
