package e2ee

import "errors"

var (
	// ErrInvalidCredential is a device credential that is not one: not
	// the BP-MLS-1 layout, or a signature that does not verify.
	ErrInvalidCredential = errors.New("e2ee: invalid device credential")
	// ErrInvalidKeyPackage is a key package that is not a device's.
	ErrInvalidKeyPackage = errors.New("e2ee: invalid key package")
	// ErrForeignLeaf is a group member whose leaf is not a device's: its
	// credential is not a device credential, or names another key than the
	// one that signs the leaf.
	ErrForeignLeaf = errors.New("e2ee: a group member is not a device")
	// ErrNoKeyPackage is a welcome made for none of the key packages given.
	ErrNoKeyPackage = errors.New("e2ee: no key package for this welcome")
	// ErrNotMLS is bytes that are not the MLS message expected.
	ErrNotMLS = errors.New("e2ee: not the MLS message expected")
	// ErrOpen is something sealed that does not open: another key, other
	// bound data, a wrong signature, or bytes altered.
	ErrOpen = errors.New("e2ee: cannot open")
	// ErrInvalidRecoveryText is a recovery text that is not one.
	ErrInvalidRecoveryText = errors.New("e2ee: invalid recovery text")
	// ErrInvalidLinkCode is a link code that is not one.
	ErrInvalidLinkCode = errors.New("e2ee: invalid link code")
	// ErrInvalidPasswordParams is password settings that cannot be read.
	ErrInvalidPasswordParams = errors.New("e2ee: invalid password settings")
)
