package types

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

var (
	// ErrInvalidFormat is returned when using an invalid UUID format.
	ErrInvalidFormat = errors.New("invalid UUID format")
	// ErrInvalidVersion is returned when using an invalid UUID version.
	ErrInvalidVersion = errors.New("invalid UUID version")
)

// IDV7 represents a RFC9562 UUID v7.
type IDV7 struct {
	ID uuid.UUID
}

// NewIDV7 creates a new V7 from a string.
func NewIDV7(value string) (IDV7, error) {
	u, err := uuid.Parse(value)
	if err != nil {
		return IDV7{}, fmt.Errorf("%w: %w", ErrInvalidFormat, err)
	}
	return NewIDV7FromUUID(u)
}

// NewIDV7Random creates a random V7 uuid.
func NewIDV7Random() IDV7 {
	id, err := uuid.NewV7()
	if err != nil {
		panic(err)
	}
	return IDV7{ID: id}
}

// NewIDV7FromUUID creates a new V7 from a github.com/google/uuid.UUID.
func NewIDV7FromUUID(u uuid.UUID) (IDV7, error) {
	if u.Variant() != uuid.RFC4122 {
		return IDV7{}, fmt.Errorf("%w: variant is not RFC9562", ErrInvalidVersion)
	}
	if u.Version() != 7 {
		return IDV7{}, fmt.Errorf("%w: %d", ErrInvalidVersion, u.Version())
	}
	return IDV7{ID: u}, nil
}

// Zero tells if the id has a zero value.
func (v IDV7) Zero() bool {
	return v.ID == uuid.Nil
}

// String implements [fmt.Stringer].
func (v IDV7) String() string {
	return v.ID.String()
}

// Equal implements equality check.
func (v IDV7) Equal(other IDV7) bool {
	return v.String() == other.String()
}

// MarshalJSON implements [json.Marshaler].
func (v IDV7) MarshalJSON() ([]byte, error) {
	return json.Marshal(v.ID.String())
}

// UnmarshalJSON implements [json.Unmarshaler].
func (v *IDV7) UnmarshalJSON(dat []byte) error {
	var str string
	if err := json.Unmarshal(dat, &str); err != nil {
		return err
	}
	u, err := NewIDV7(str)
	if err != nil {
		return err
	}
	v.ID = u.ID
	return nil
}

// Value implements [driver.Valuer].
func (v IDV7) Value() (driver.Value, error) {
	return v.ID.Value()
}

// Scan implements [sql.Scanner].
func (v *IDV7) Scan(src any) error {
	var u uuid.UUID
	if err := u.Scan(src); err != nil {
		return err
	}
	parsed, err := NewIDV7FromUUID(u)
	if err != nil {
		return err
	}
	v.ID = parsed.ID
	return nil
}
