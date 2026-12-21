//go:generate bptool go-enum --output-suffix=.enum --marshal --values --no-iota
package auth

import (
	"regexp"
	"strings"
)

// ClientHeader is the header in which a client says what it is, as
// `<kind>/<version>` (`web/1.2.3`, `desktop/dev`). It names the session at
// sign-in, and lets the instance refuse an app older than its minimum
// version of it (appversions): it never grants anything.
const ClientHeader = "X-BusyPeople-Client"

// maxUserAgent is the longest user agent kept on a session.
const maxUserAgent = 256

// ClientKind is the kind of client that opened a session, from
// [ClientHeader]. New clients add a value.
/*
ENUM(
web      // The web app, in a browser
desktop  // The desktop app
android  // The Android app
iphone   // The iOS app on a phone
ipad     // The iOS app on a tablet
cli      // The command line app
unknown  // Anything else
).
*/
type ClientKind string

// EndReason is why a session ended, stored on it so its device can be
// told. A session past its expiration without a reason expired.
/*
ENUM(
signed_out        // The session signed itself out
ended_elsewhere   // The user ended it from another session
password_changed  // The user changed their password and signed the other sessions out
password_reset    // The user reset their password and signed every session out
ended_by_admin    // An instance admin, or an admin of its workspace, signed it out
account_deactivated // An instance admin deactivated the account
expired           // Never stored: the session reached its expiration
).
*/
type EndReason string

// Client is what a client says it is.
type Client struct {
	Kind ClientKind
	// Version is the client's version; empty when not given or not
	// valid.
	Version string
}

var clientVersionRe = regexp.MustCompile(`^[A-Za-z0-9._+-]{1,32}$`)

// ParseClient reads a [ClientHeader] value. An unknown kind is
// [ClientKindUnknown], or [ClientKindWeb] when there is no header and the
// user agent is a browser's (web builds from before the header). A version
// that is not `[A-Za-z0-9._+-]{1,32}` is dropped; the kind is kept.
func ParseClient(header, userAgent string) Client {
	header = strings.TrimSpace(header)
	if header == "" {
		if isBrowser(userAgent) {
			return Client{Kind: ClientKindWeb}
		}
		return Client{Kind: ClientKindUnknown}
	}
	kindStr, version, _ := strings.Cut(header, "/")
	kind, err := ParseClientKind(strings.ToLower(strings.TrimSpace(kindStr)))
	if err != nil {
		kind = ClientKindUnknown
	}
	version = strings.TrimSpace(version)
	if !clientVersionRe.MatchString(version) {
		version = ""
	}
	return Client{Kind: kind, Version: version}
}

// TruncateUserAgent cuts a user agent to the length kept on a session.
func TruncateUserAgent(userAgent string) string {
	if len(userAgent) <= maxUserAgent {
		return userAgent
	}
	// Do not cut a multi-byte character in two.
	cut := maxUserAgent
	for cut > 0 && userAgent[cut]&0xC0 == 0x80 {
		cut--
	}
	return userAgent[:cut]
}

// Native tells whether the kind is a client that does not run in a
// browser: the desktop, mobile and command line apps. This is the one list
// of them. Their realtime tickets skip the socket's Origin check: the
// check guards against pages of other sites opening a browser's socket,
// and the ticket, from an authenticated request, is the credential.
func (k ClientKind) Native() bool {
	switch k {
	case ClientKindCli, ClientKindDesktop, ClientKindAndroid, ClientKindIphone, ClientKindIpad:
		return true
	case ClientKindWeb, ClientKindUnknown:
	}
	return false
}

func isBrowser(userAgent string) bool {
	return strings.HasPrefix(userAgent, "Mozilla/")
}
