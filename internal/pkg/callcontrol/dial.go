package callcontrol

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

// dialTimeout caps the opening of a connection.
const dialTimeout = 15 * time.Second

var (
	// ErrInvalidURL is returned for an API address nodes cannot use.
	ErrInvalidURL = errors.New("invalid API address: give one that starts with https:// or http://")
	// ErrKeyRefused is returned when the API does not know the node's key.
	ErrKeyRefused = errors.New("the API refused the node's key")
)

// Dialer opens a connection to the API.
type Dialer func(ctx context.Context) (Conn, error)

// Dial gives the dialer of a node that is a process of its own: the API's
// public address, and the node's key.
func Dial(api, key string) (Dialer, error) {
	address, err := controlURL(api)
	if err != nil {
		return nil, err
	}
	dialer := &websocket.Dialer{
		Proxy:            http.ProxyFromEnvironment,
		HandshakeTimeout: dialTimeout,
		Subprotocols:     []string{Subprotocol},
	}
	header := http.Header{"Authorization": {"Bearer " + key}}
	return func(ctx context.Context) (Conn, error) {
		conn, response, dialErr := dialer.DialContext(ctx, address, header)
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
		if dialErr != nil {
			if response != nil && response.StatusCode == http.StatusUnauthorized {
				return nil, ErrKeyRefused
			}
			if response != nil {
				return nil, fmt.Errorf("the API answered %d: %w", response.StatusCode, dialErr)
			}
			return nil, fmt.Errorf("failed to reach the API: %w", dialErr)
		}
		return NewSocket(conn, PingInterval, Silence), nil
	}, nil
}

// controlURL is the address of the protocol, from the API's public address.
func controlURL(api string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(api))
	if err != nil || u.Host == "" {
		return "", ErrInvalidURL
	}
	switch u.Scheme {
	case "https", "wss":
		u.Scheme = "wss"
	case "http", "ws":
		u.Scheme = "ws"
	default:
		return "", ErrInvalidURL
	}
	u.Path = strings.TrimSuffix(strings.TrimSuffix(u.Path, "/"), Path) + Path
	u.RawPath, u.RawQuery, u.Fragment = "", "", ""
	return u.String(), nil
}
