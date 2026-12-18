package types

import (
	"database/sql/driver"
	"encoding/json"

	"github.com/google/uuid"
)

// NullIDV7 represents a nullable RFC9562 UUID v7.
type NullIDV7 struct {
	IDV7  IDV7 `json:"value"`
	Valid bool `json:"valid"`
}

// NewNullIDV7 creates a new NullV7 from a string ptr.
func NewNullIDV7(id *string) (NullIDV7, error) {
	if id == nil || *id == "" {
		return NullIDV7{}, nil
	}
	v, err := NewIDV7(*id)
	if err != nil {
		return NullIDV7{}, err
	}
	return NullIDV7{IDV7: v, Valid: true}, nil
}

// NewNullIDV7Random creates a new random valid NullV7.
func NewNullIDV7Random() NullIDV7 {
	id := NewIDV7Random()
	return NullIDV7{IDV7: id, Valid: true}
}

// NewNullIDV7FromIDV7 creates a new NullV7 from a V7 ptr.
func NewNullIDV7FromIDV7(id *IDV7) NullIDV7 {
	if id == nil {
		return NullIDV7{}
	}
	if id.Zero() {
		return NullIDV7{}
	}
	return NullIDV7{IDV7: *id, Valid: true}
}

// NewNullIDV7FromOptionalIDV7 creates a new NullV7 from a V7 optional parameter.
func NewNullIDV7FromOptionalIDV7(id []IDV7) NullIDV7 {
	if len(id) == 0 {
		return NullIDV7{}
	}
	if id[0].Zero() {
		return NullIDV7{}
	}
	return NullIDV7{IDV7: id[0], Valid: true}
}

// NewNullIDV7FromUUID creates a new NullV7 from a github.com/google/uuid.UUID ptr.
func NewNullIDV7FromUUID(id *uuid.UUID) (NullIDV7, error) {
	if id == nil {
		return NullIDV7{}, nil
	}
	if *id == uuid.Nil {
		return NullIDV7{}, nil
	}
	v, err := NewIDV7FromUUID(*id)
	if err != nil {
		return NullIDV7{}, err
	}
	return NullIDV7{IDV7: v, Valid: true}, nil
}

// NewNullIDV7FromNullUUID creates a new NullV7 from a github.com/google/uuid.NullUUID.
func NewNullIDV7FromNullUUID(id uuid.NullUUID) NullIDV7 {
	if !id.Valid {
		return NullIDV7{}
	}
	v, err := NewIDV7FromUUID(id.UUID)
	if err != nil || v.Zero() {
		return NullIDV7{}
	}
	return NullIDV7{IDV7: v, Valid: true}
}

// String implements [fmt.Stringer].
func (v NullIDV7) String() string {
	if !v.Valid {
		return ""
	}
	return v.IDV7.String()
}

// Zero returns true if the NullV7 is invalid or contains a zero UUID.
func (v NullIDV7) Zero() bool {
	return !v.Valid || v.IDV7.Zero()
}

// MarshalJSON implements [json.Marshaler].
func (v NullIDV7) MarshalJSON() ([]byte, error) {
	if v.Zero() {
		return []byte("null"), nil
	}
	return json.Marshal(v.String())
}

// UnmarshalJSON implements [json.Unmarshaler].
func (v *NullIDV7) UnmarshalJSON(dat []byte) error {
	if string(dat) == "null" {
		v.Valid = false
		v.IDV7 = IDV7{}
		return nil
	}
	var str string
	if err := json.Unmarshal(dat, &str); err != nil {
		return err
	}
	u, err := NewIDV7(str)
	if err != nil {
		return err
	}
	v.IDV7 = u
	v.Valid = true
	return nil
}

// Value implements [driver.Valuer].
func (v NullIDV7) Value() (driver.Value, error) {
	u := uuid.NullUUID{}
	if v.Valid && !v.Zero() {
		u.Valid = true
		u.UUID = v.IDV7.ID
	}
	return u.Value()
}

// Scan implements [sql.Scanner].
func (v *NullIDV7) Scan(src any) error {
	var u uuid.NullUUID
	if err := u.Scan(src); err != nil {
		return err
	}
	if !u.Valid || u.UUID == uuid.Nil {
		v.Valid = false
		v.IDV7 = IDV7{}
		return nil
	}
	parsed, err := NewNullIDV7FromUUID(&u.UUID)
	if err != nil {
		return err
	}
	v.IDV7 = parsed.IDV7
	v.Valid = parsed.Valid
	return nil
}
