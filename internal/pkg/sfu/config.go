package sfu

import (
	"time"

	"busypeople.tech/server/internal/pkg/rest/middlewares/remoteaddr"
	"busypeople.tech/server/pkg/config"
)

// Config is the configuration of the SFU process. Everything else comes
// from the instance settings of chats: the room token secret
// (calls.sfu_secret), the path of calls.sfu_url, and the STUN servers of
// calls.ice_urls.
type Config struct {
	// Embedded runs the SFU inside the API server (cmd/server), at /sfu,
	// instead of as cmd/sfu: for development and a single small instance
	// (see "Running the SFU" in cmd/sfu/README.md).
	Embedded bool `env:"EMBEDDED"`
	// Listen is the address of the signaling HTTP server; TLS (wss) ends
	// at the reverse proxy in front of it.
	Listen string `env:"LISTEN" envDefault:":8090"`
	// UDPPortMin and UDPPortMax bound the UDP ports of media.
	UDPPortMin uint16 `env:"UDP_PORT_MIN" envDefault:"50000" validate:"min=1024"`
	UDPPortMax uint16 `env:"UDP_PORT_MAX" envDefault:"50999" validate:"gtefield=UDPPortMin"`
	// PublicIPs are the public addresses of the host, announced as ICE
	// host candidates, when the SFU runs behind a 1:1 NAT (a container).
	PublicIPs []string `env:"PUBLIC_IPS" validate:"dive,ip"`
	// TrustedProxies are the proxies whose X-Forwarded-For gives the
	// client address of sockets: comma-separated IPs or CIDRs. Empty, the
	// header is ignored. Embedded, the API server's REST_TRUSTED_PROXIES
	// applies instead.
	TrustedProxies remoteaddr.Proxies `env:"TRUSTED_PROXIES"`
	// Timings are the protocol's delays. Not read from the environment:
	// [DefaultTimings] unless set otherwise (tests).
	Timings Timings
}

// Timings are the delays of the protocol.
type Timings struct {
	// Join is how long a socket has to send its join frame.
	Join time.Duration
	// Silence closes a socket that sent nothing for that long.
	Silence time.Duration
	// Grace keeps the tracks of a device whose socket dropped.
	Grace time.Duration
	// ICERestart restarts ICE on a subscribe connection disconnected for
	// that long.
	ICERestart time.Duration
	// MaxCall ends a room, like the API ends its call.
	MaxCall time.Duration
	// Speaking is the shortest delay between two speaking frames of a
	// device.
	Speaking time.Duration
}

// DefaultTimings are the delays of the protocol.
func DefaultTimings() Timings {
	return Timings{
		Join:       5 * time.Second,
		Silence:    60 * time.Second,
		Grace:      10 * time.Second,
		ICERestart: 5 * time.Second,
		MaxCall:    12 * time.Hour,
		Speaking:   300 * time.Millisecond,
	}
}

func newConfig() (Config, error) {
	cfg, err := config.Parse[Config]("SFU")
	if err != nil {
		return Config{}, err
	}
	cfg.Timings = DefaultTimings()
	return cfg, nil
}
