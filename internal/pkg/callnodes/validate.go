package callnodes

import (
	"errors"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/pion/stun/v4"

	"busypeople.tech/server/internal/pkg/db/repository"
)

const (
	// MaxNameLength is the most characters of a node's name.
	MaxNameLength = 128
	// MaxRegionLength is the most characters of a node's region.
	MaxRegionLength = 64
	// MaxCapacity is the largest capacity of a node.
	MaxCapacity = 100_000
	// MaxTURNURLs is the most addresses of a TURN server.
	MaxTURNURLs = 8
	// maxURLLength is the most bytes of an address.
	maxURLLength = 2048
)

// The reasons a node is refused. Several may be joined: check each with
// [errors.Is].
var (
	// ErrInvalidKind is returned for a node neither SFU nor TURN server.
	ErrInvalidKind = errors.New("invalid call node kind")
	// ErrInvalidName is returned for an empty or too long name.
	ErrInvalidName = errors.New("invalid call node name")
	// ErrInvalidRegion is returned for a too long region.
	ErrInvalidRegion = errors.New("invalid call node region")
	// ErrInvalidCapacity is returned for a capacity out of bounds.
	ErrInvalidCapacity = errors.New("invalid call node capacity")
	// ErrInvalidState is returned for a state neither active nor draining.
	ErrInvalidState = errors.New("invalid call node state")
	// ErrMissingURL is returned for an SFU without address.
	ErrMissingURL = errors.New("an SFU needs a url")
	// ErrInvalidURL is returned for an SFU address that is not a ws:// or
	// wss:// one.
	ErrInvalidURL = errors.New("invalid SFU url")
	// ErrURLNotAllowed is returned for a TURN server with an SFU address.
	ErrURLNotAllowed = errors.New("a TURN server has no url")
	// ErrMissingTURNURLs is returned for a TURN server without address.
	ErrMissingTURNURLs = errors.New("a TURN server needs turn_urls")
	// ErrInvalidTURNURLs is returned for addresses of a TURN server that
	// are not turn: or turns: ones, or are too many.
	ErrInvalidTURNURLs = errors.New("invalid turn_urls")
	// ErrTURNURLsNotAllowed is returned for an SFU with TURN addresses.
	ErrTURNURLsNotAllowed = errors.New("an SFU has no turn_urls")
)

// fields are what an admin chooses of a node.
type fields struct {
	kind     repository.CallNodeKind
	name     string
	url      string
	turnURLs []string
	region   string
	capacity int32
	state    repository.CallNodeState
}

// equal tells whether two nodes have the same fields.
func (f fields) equal(o fields) bool {
	return f.kind == o.kind && f.name == o.name && f.url == o.url && slices.Equal(f.turnURLs, o.turnURLs) &&
		f.region == o.region && f.capacity == o.capacity && f.state == o.state
}

// normalized drops the spaces around the texts.
func (f fields) normalized() fields {
	f.name, f.url, f.region = strings.TrimSpace(f.name), strings.TrimSpace(f.url), strings.TrimSpace(f.region)
	urls := make([]string, len(f.turnURLs))
	for i, u := range f.turnURLs {
		urls[i] = strings.TrimSpace(u)
	}
	f.turnURLs = urls
	return f
}

// validate gives every reason to refuse the fields, joined.
func (f fields) validate() error {
	var errs []error
	if f.name == "" || utf8.RuneCountInString(f.name) > MaxNameLength {
		errs = append(errs, ErrInvalidName)
	}
	if utf8.RuneCountInString(f.region) > MaxRegionLength {
		errs = append(errs, ErrInvalidRegion)
	}
	if f.capacity < 1 || f.capacity > MaxCapacity {
		errs = append(errs, ErrInvalidCapacity)
	}
	if !f.state.Valid() {
		errs = append(errs, ErrInvalidState)
	}
	switch f.kind {
	case repository.CallNodeKindSfu:
		if f.url == "" {
			errs = append(errs, ErrMissingURL)
		} else if !validSFUURL(f.url) {
			errs = append(errs, ErrInvalidURL)
		}
		if len(f.turnURLs) > 0 {
			errs = append(errs, ErrTURNURLsNotAllowed)
		}
	case repository.CallNodeKindTurn:
		if f.url != "" {
			errs = append(errs, ErrURLNotAllowed)
		}
		if len(f.turnURLs) == 0 {
			errs = append(errs, ErrMissingTURNURLs)
		} else if len(f.turnURLs) > MaxTURNURLs || slices.ContainsFunc(f.turnURLs, invalidTURNURL) {
			errs = append(errs, ErrInvalidTURNURLs)
		}
	default:
		errs = append(errs, ErrInvalidKind)
	}
	return errors.Join(errs...)
}

// validSFUURL tells whether an address is a WebSocket one that browsers can
// open: they refuse credentials and fragments.
func validSFUURL(raw string) bool {
	if len(raw) > maxURLLength {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "ws" || u.Scheme == "wss") && u.Hostname() != "" &&
		u.User == nil && u.Fragment == ""
}

// invalidTURNURL tells whether an address is not a TURN server's.
func invalidTURNURL(raw string) bool {
	if len(raw) > maxURLLength {
		return true
	}
	u, err := stun.ParseURI(raw)
	return err != nil || (u.Scheme != stun.SchemeTypeTURN && u.Scheme != stun.SchemeTypeTURNS)
}
