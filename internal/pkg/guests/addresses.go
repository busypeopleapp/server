package guests

import (
	"errors"
	"net/mail"
	"slices"
	"strings"
)

// maxAddressLength is the longest email address (RFC 5321).
const maxAddressLength = 254

// ErrNoMailing is returned when inviting someone by email while mailing is
// off.
var ErrNoMailing = errors.New("mailing is disabled")

// AddressesError is returned when inviting malformed email addresses.
type AddressesError struct {
	Addresses []string
}

// Error names the addresses.
func (e *AddressesError) Error() string {
	return "invalid email addresses: " + strings.Join(e.Addresses, ", ")
}

// MembersError is returned when inviting by email active members of the
// workspace, who have access as members.
type MembersError struct {
	Addresses []string
}

// Error names the addresses.
func (e *MembersError) Error() string {
	return "addresses of members of the workspace: " + strings.Join(e.Addresses, ", ")
}

// CleanAddress reads an email address given to invite someone: lowercase,
// alone (no name). False for a malformed one.
func CleanAddress(address string) (string, bool) {
	address = strings.ToLower(strings.TrimSpace(address))
	if len(address) > maxAddressLength {
		return address, false
	}
	parsed, err := mail.ParseAddress(address)
	return address, err == nil && parsed.Address == address
}

// CleanAddresses reads email addresses given to invite people, once each:
// [AddressesError] names the malformed ones.
func CleanAddresses(list []string) ([]string, error) {
	out := make([]string, 0, len(list))
	var bad []string
	for _, a := range list {
		address, ok := CleanAddress(a)
		switch {
		case !ok:
			bad = append(bad, address)
		case !slices.Contains(out, address):
			out = append(out, address)
		}
	}
	if len(bad) > 0 {
		return nil, &AddressesError{Addresses: bad}
	}
	return out, nil
}
