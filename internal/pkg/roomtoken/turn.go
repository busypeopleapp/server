package roomtoken

import (
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // the TURN REST scheme mandates HMAC-SHA1
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"

	"busypeople.tech/server/pkg/types"
)

// ErrInvalidTURNUsername is returned for a TURN username that
// [TURNCredentials] did not make.
var ErrInvalidTURNUsername = errors.New("invalid TURN username")

// TURNUser is what a TURN username tells.
type TURNUser struct {
	ExpiresAt time.Time
	User      types.IDV7
	// KeyID is the key of the credential; empty with a secret set by an
	// instance admin, which has no identifier.
	KeyID string
}

// TURNCredentials derives short-lived TURN credentials (the TURN REST
// scheme coturn and pion/turn support): the username is the expiry Unix
// time, the user and, unless empty, the identifier of the key; the
// credential is the base64 HMAC-SHA1 of the username.
func TURNCredentials(secret, keyID string, user types.IDV7, expires time.Time) (string, string) {
	username := strconv.FormatInt(expires.Unix(), 10) + ":" + user.String()
	if keyID != "" {
		username += ":" + keyID
	}
	return username, TURNCredential(secret, username)
}

// TURNCredential is the credential of a TURN username under a secret.
func TURNCredential(secret, username string) string {
	mac := hmac.New(sha1.New, []byte(secret))
	mac.Write([]byte(username))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// ParseTURNUsername reads a username of [TURNCredentials]. It proves
// nothing: the credential does.
func ParseTURNUsername(username string) (TURNUser, error) {
	expires, rest, ok := strings.Cut(username, ":")
	if !ok {
		return TURNUser{}, ErrInvalidTURNUsername
	}
	unix, err := strconv.ParseInt(expires, 10, 64)
	if err != nil {
		return TURNUser{}, ErrInvalidTURNUsername
	}
	id, keyID, hasKey := strings.Cut(rest, ":")
	if hasKey && (keyID == "" || strings.Contains(keyID, ":")) {
		return TURNUser{}, ErrInvalidTURNUsername
	}
	user, err := types.NewIDV7(id)
	if err != nil {
		return TURNUser{}, ErrInvalidTURNUsername
	}
	return TURNUser{ExpiresAt: time.Unix(unix, 0), User: user, KeyID: keyID}, nil
}
