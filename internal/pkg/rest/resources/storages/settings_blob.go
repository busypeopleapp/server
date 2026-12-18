package storages

import "encoding/json"

// UnwrapSettingsBlob normalises the `settings` field for the routes that
// accept it as raw JSON. Some admin UIs build the settings as a single
// text field and send the body as `{"settings":"{\"k\":\"v\"}"}` instead
// of `{"settings":{"k":"v"}}` — the wire format then carries a JSON
// string (starts with a `"` byte) rather than a JSON object. We unwrap
// the string once so the driver's parser sees the same object bytes
// either way; clients that already send an object are passed through
// unchanged.
//
// A malformed JSON string is returned verbatim so the driver's own
// parser surfaces the original "decode settings" error rather than a
// confusing layer-mismatch one.
func UnwrapSettingsBlob(raw json.RawMessage) []byte {
	if len(raw) == 0 || raw[0] != '"' {
		return []byte(raw)
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return []byte(raw)
	}
	return []byte(s)
}
