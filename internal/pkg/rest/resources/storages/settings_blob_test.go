package storages_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/rest/resources/storages"
)

func Test_UnwrapSettingsBlob(t *testing.T) {
	t.Run("plain object passes through", func(t *testing.T) {
		raw := json.RawMessage(`{"root_path":"/x"}`)
		got := storages.UnwrapSettingsBlob(raw)
		assert.JSONEq(t, `{"root_path":"/x"}`, string(got))
	})

	t.Run("double-encoded JSON string is unwrapped once", func(t *testing.T) {
		// What the (broken-but-common) admin-UI form posts when it builds
		// the settings as a single text field — matches the curl shape:
		//   {"settings":"{\"file_mode\":384,\"root_path\":\"/tmp/test\"}",...}
		raw := json.RawMessage(`"{\"file_mode\":384,\"root_path\":\"/tmp/test\"}"`)
		got := storages.UnwrapSettingsBlob(raw)
		assert.JSONEq(t, `{"file_mode":384,"root_path":"/tmp/test"}`, string(got))
	})

	t.Run("nil is returned unchanged", func(t *testing.T) {
		got := storages.UnwrapSettingsBlob(nil)
		assert.Empty(t, got)
	})

	t.Run("empty bytes returned unchanged", func(t *testing.T) {
		got := storages.UnwrapSettingsBlob(json.RawMessage(""))
		assert.Empty(t, got)
	})

	t.Run("malformed JSON string passes through unchanged", func(t *testing.T) {
		// Starts with `"` but is not a parseable JSON string. The driver's
		// own parser will surface the actual decode error — we don't want
		// to swallow it here.
		raw := json.RawMessage(`"unterminated`)
		got := storages.UnwrapSettingsBlob(raw)
		assert.Equal(t, `"unterminated`, string(got))
	})

	t.Run("array passes through unchanged", func(t *testing.T) {
		// Drivers will reject this, but UnwrapSettingsBlob is not
		// responsible for content validation — only for normalising the
		// double-encoded-string quirk.
		raw := json.RawMessage(`[1,2,3]`)
		got := storages.UnwrapSettingsBlob(raw)
		assert.Equal(t, `[1,2,3]`, string(got))
	})
}
