package repository

import (
	"encoding/json"
	"fmt"
)

// MarshalJSON implements [json.Marshaler].
func (l Locale) MarshalJSON() ([]byte, error) {
	return json.Marshal(string(l))
}

// UnmarshalJSON implements [json.Unmarshaler].
func (l *Locale) UnmarshalJSON(dat []byte) error {
	var str string
	if err := json.Unmarshal(dat, &str); err != nil {
		return err
	}
	if str == "" {
		*l = LocaleEnUS
		return nil
	}
	newLocale := Locale(str)
	if !newLocale.Valid() {
		return fmt.Errorf("unsupported locale: %s", str)
	}
	*l = newLocale
	return nil
}
