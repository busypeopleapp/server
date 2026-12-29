package integrations

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"syscall"
	"time"

	"busypeople.tech/server/internal/pkg/oauth"
)

// The headers of a webhook.
const (
	// HeaderEvent is the event type, e.g. `task.updated`.
	HeaderEvent = "X-BusyPeople-Event"
	// HeaderEventID is the event id: the same on each attempt, so the
	// integration drops duplicates.
	HeaderEventID = "X-BusyPeople-Event-Id"
	// HeaderInstallation is the integration's id in the workspace.
	HeaderInstallation = "X-BusyPeople-Installation"
	// HeaderTimestamp is when the request was signed, in Unix seconds.
	HeaderTimestamp = "X-BusyPeople-Timestamp"
	// HeaderSignature is `v1=` and the hex HMAC-SHA256 of
	// "<timestamp>.<body>" with the integration's signing secret.
	HeaderSignature = "X-BusyPeople-Signature"
)

const (
	// WebhookTimeout is how long a webhook may take to answer; past it,
	// the attempt failed.
	WebhookTimeout = 10 * time.Second
	// signatureVersion prefixes the signature.
	signatureVersion = "v1="
	// webhookUserAgent is the User-Agent of the webhooks.
	webhookUserAgent = "BusyPeople-Webhooks/1"
	// setupUserAgent is the User-Agent of the setups without a browser.
	setupUserAgent = "BusyPeople-Setup/1"
	// maxWebhookAnswer is what is read of an answer, then dropped.
	maxWebhookAnswer = 64 << 10
)

// SignWebhook signs a webhook's body at a time: `v1=` and the hex
// HMAC-SHA256 of "<timestamp>.<body>" with the signing secret.
func SignWebhook(secret string, timestamp int64, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strconv.FormatInt(timestamp, 10)))
	mac.Write([]byte("."))
	mac.Write(body)
	return signatureVersion + hex.EncodeToString(mac.Sum(nil))
}

// WebhookReach is where a webhook may be posted.
type WebhookReach int

const (
	// ReachPublic posts over https to public addresses only.
	ReachPublic WebhookReach = iota
	// ReachPrivate posts over https to any address
	// ([SettingsAllowPrivateWebhooks]).
	ReachPrivate
	// ReachLocal posts over http or https to any address
	// ([SettingsAllowLocal]).
	ReachLocal
)

// HTTPWebhookSender posts webhooks over https, within [WebhookTimeout],
// without following redirects, to public addresses only unless told
// otherwise (checked on the address dialed, after name resolution).
type HTTPWebhookSender struct {
	public *http.Client
	any    *http.Client
}

// NewHTTPWebhookSender creates the sender, trusting roots for TLS (the
// system's when nil).
func NewHTTPWebhookSender(roots *x509.CertPool) *HTTPWebhookSender {
	return &HTTPWebhookSender{
		public: webhookClient(oauth.IsPublicAddress, roots),
		any:    webhookClient(func(netip.Addr) bool { return true }, roots),
	}
}

// Send posts a webhook and answers the status of the answer.
func (s *HTTPWebhookSender) Send(
	ctx context.Context,
	rawURL string,
	header http.Header,
	body []byte,
	reach WebhookReach,
) (int, error) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "https" && (reach != ReachLocal || u.Scheme != "http")) || u.Host == "" {
		return 0, errors.New("not an https URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header = header.Clone()
	client := s.public
	if reach != ReachPublic {
		client = s.any
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxWebhookAnswer))
	return resp.StatusCode, nil
}

// errPrivateAddress is a webhook URL that resolves to an address the
// instance does not allow.
var errPrivateAddress = errors.New("address not allowed")

// webhookClient is an http client dialing only the addresses allow
// accepts.
func webhookClient(allow func(netip.Addr) bool, roots *x509.CertPool) *http.Client {
	dialer := &net.Dialer{Timeout: WebhookTimeout, Control: addressControl(allow)}
	return &http.Client{
		Timeout: WebhookTimeout,
		Transport: &http.Transport{
			DialContext:            dialer.DialContext,
			TLSClientConfig:        &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout:    WebhookTimeout,
			ResponseHeaderTimeout:  WebhookTimeout,
			MaxResponseHeaderBytes: 16 << 10,
			MaxIdleConnsPerHost:    4,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// addressControl refuses to connect to an address allow does not accept.
func addressControl(allow func(netip.Addr) bool) func(_, address string, _ syscall.RawConn) error {
	return func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		ip, err := netip.ParseAddr(host)
		if err != nil {
			return err
		}
		if !allow(ip) {
			return fmt.Errorf("%w: %s", errPrivateAddress, ip)
		}
		return nil
	}
}

// newWebhookSender provides the sender of webhooks.
func newWebhookSender() WebhookSender {
	return NewHTTPWebhookSender(nil)
}
