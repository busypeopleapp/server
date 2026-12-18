package i18n_test

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/i18n"
)

func TestParsePOFile(t *testing.T) {
	tests := []struct {
		file     string
		validate func(t testing.TB, got *i18n.POFile)
		wantErr  string
	}{
		{
			file: "testdata/example1.po",
			validate: func(t testing.TB, got *i18n.POFile) {
				assert.Empty(t, got.Messages, "ParsePOFile() should have returned no messages")
			},
		},

		{
			file: "testdata/example2.po",
			validate: func(t testing.TB, got *i18n.POFile) {
				require.Len(t, got.Messages, 2, "ParsePOFile() should have returned 2 messages")

				require.Len(t, got.Messages[0].MsgStr, 1, "should have parsed the message correctly")
				require.Len(t, got.Messages[1].MsgStr, 1, "should have parsed the message correctly")

				assert.Equal(
					t,
					"Enter the new value",
					got.Messages[0].MsgID,
					"should have parsed the message correctly",
				)
				assert.Equal(
					t,
					" Entrez la nouvelle valeur .",
					got.Messages[0].MsgStr[0],
					"should have parsed the message correctly",
				)
			},
		},

		{
			file: "testdata/example3.po",
			validate: func(t testing.TB, got *i18n.POFile) {
				require.Len(t, got.Messages, 3, "ParsePOFile() should have returned 3 messages")

				require.Empty(t, got.Messages[0].MsgStr, "should have parsed the header correctly")
				assert.Equal(t, "%d selected", got.Messages[0].MsgID, "should have parsed the message correctly")
				assert.Empty(t, got.Messages[0].MsgStr, "should have parsed the message correctly")

				assert.Equal(
					t,
					"Load %d more document",
					got.Messages[1].MsgID,
					"should have parsed the message correctly",
				)
				require.Len(t, got.Messages[1].MsgStr, 6, "should have parsed the message correctly")
				assert.Equal(
					t,
					"حمّل %d مستند إضافي",
					got.Messages[1].MsgStr[5],
					"should have parsed the message correctly",
				)

				assert.Equal(t, "%d cat", got.Messages[2].MsgID, "should have parsed the message correctly")
				assert.Equal(t, "%d cats", got.Messages[2].MsgIDPlural, "should have parsed the message correctly")
				require.Len(t, got.Messages[2].MsgStr, 6, "should have parsed the message correctly")
				assert.Empty(t, got.Messages[2].MsgStr[1], "should have parsed the message correctly")
				assert.Equal(t, "%d \\chat", got.Messages[2].MsgStr[3], "should have parsed the message correctly")
				assert.Equal(t, "%d chats", got.Messages[2].MsgStr[5], "should have parsed the message correctly")
				assert.Equal(
					t,
					"this is a context",
					got.Messages[2].MsgContext,
					"should have parsed the message correctly",
				)
			},
		},

		{
			file:    "testdata/unterminated_string.po",
			wantErr: "error at line 5: unterminated string",
		},

		{
			file:    "testdata/no_value.po",
			wantErr: "error at line 6: missing value",
		},

		{
			file:    "testdata/bad_quoting.po",
			wantErr: "error at line 6: bad quoting : invalid syntax",
		},

		{
			file:    "testdata/header_after_message.po",
			wantErr: "header must be before message \"hello\"",
		},

		{
			file:    "testdata/invalid_header.po",
			wantErr: "invalid header: missing Plural-Forms entry",
		},

		{
			file:    "testdata/invalid_header2.po",
			wantErr: "invalid header: invalid nplurals in Plural-Forms entry:",
		},

		{
			file:    "testdata/no_header.po",
			wantErr: "file has no header",
		},

		{
			file:    "testdata/error_last_message.po",
			wantErr: "message \"how\" has 3 plurals, should have 2",
		},

		{
			file:    "testdata/msg_plural_no_msgid.po",
			wantErr: "msgid_plural without msgid at line 16",
		},

		{
			file:    "testdata/bad_msgstr_index.po",
			wantErr: "invalid msgstr index at line 7",
		},

		{
			file:    "testdata/unknown_keyword.po",
			wantErr: "unknown keyword: \"blah\" at line 7",
		},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			f, err := os.Open(tt.file)
			require.NoError(t, err)
			defer f.Close()
			got, err := i18n.ParsePOFile(f)
			if tt.wantErr != "" {
				assert.Empty(t, got, "ParsePOFile() should have returned no messages")
				require.Error(t, err, "ParsePOFile() should have returned an error")
				require.ErrorContains(t, err, tt.wantErr, "ParsePOFile() should have returned the valid error")
				return
			}
			require.NoError(t, err, "ParsePOFile() should not have returned an error")
			tt.validate(t, got)
		})
	}
}
