# iplimiter

Caps how often an IP address opens a WebSocket, for the paths served outside the rate limits of the API's routes: the signaling of the [SFU](../sfu/README.md) and the control channel of the [call nodes](../callnodes/README.md).

- `New(limit, window)` creates a limiter, in memory: each process counts on its own.
- `Allow(ip, now)` counts an attempt, and tells whether it is within the limit. Windows are fixed, and start at an address's first attempt.
