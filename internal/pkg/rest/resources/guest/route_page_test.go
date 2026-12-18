package guest_test

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/rest/resources/guest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_Page(t *testing.T) {
	in := guest.SessionInput{Link: "secret", GuestSession: "token"}
	r, m := getGuests(t)
	page := guests.Page{CanApprove: true, Approval: &documents.Approval{Version: 3, Decision: "changes_requested"},
		Name: "Contract", Version: 3, SavedAt: time.Now(), Content: json.RawMessage(`{"type":"doc","content":[]}`),
	}
	m.EXPECT().Page(mock.Anything, "secret", "token").Return(page, nil).Once()
	resp, err := r.HandleGetPage(t.Context(), in)
	require.NoError(t, err)
	assert.Equal(t, guest.PageOutput{
		Name: "Contract", Version: 3, SavedAt: page.SavedAt, Content: page.Content, CanApprove: true,
		Approval: &guest.ApprovalOutput{Version: 3, Decision: "changes_requested"},
	}, resp.Response)
	assert.Equal(t, "private, no-store", resp.Headers.Get("Cache-Control"))

	m.EXPECT().PageVersion(mock.Anything, "secret", "token").Return(int32(4), nil).Once()
	resp, err = r.HandleGetPageVersion(t.Context(), in)
	require.NoError(t, err)
	assert.Equal(t, guest.PageVersionOutput{Version: 4}, resp.Response)

	id := types.NewIDV7Random()
	for mime, want := range map[string]string{"image/png": "inline", "text/plain": "attachment"} {
		f := files.FromDB(&repository.File{ID: id, Name: "a b", MimeType: mime, SizeBytes: 1})
		m.EXPECT().PageFile(mock.Anything, "secret", "token", id).
			Return(f, io.NopCloser(strings.NewReader("x")), nil).Once()
		resp, err = r.HandleGetPageFile(t.Context(), guest.PageFileInput{Link: "secret", GuestSession: "token", ID: id})
		require.NoError(t, err)
		assert.Equal(t, want+"; filename*=UTF-8''a%20b", resp.Headers.Get("Content-Disposition"))
		assert.Equal(t, "private, no-store", resp.Headers.Get("Cache-Control"))
		assert.Equal(t, int64(1), resp.ContentLength)
	}

	m.EXPECT().PageFile(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil, nil, guests.ErrNoSuchFile).Once()
	_, err = r.HandleGetPageFile(t.Context(), guest.PageFileInput{})
	restErr, ok := errors.AsType[*resterrors.Error](err)
	require.True(t, ok)
	assert.Equal(t, resterrors.NotFound, restErr.Type)
}

func Test_Resource_PutPageApproval(t *testing.T) {
	r, m := getGuests(t)
	in := guest.PutPageApprovalInput{Link: "secret", GuestSession: "token", Version: 3, Note: new("Fine")}
	for given, want := range map[string]documents.Decision{
		"":                  repository.DocumentApprovalDecisionApproved,
		"approved":          repository.DocumentApprovalDecisionApproved,
		"changes_requested": repository.DocumentApprovalDecisionChangesRequested,
	} {
		in.Decision = given
		m.EXPECT().ApprovePage(mock.Anything, "secret", "token", int32(3), want, in.Note).
			Return(documents.Approval{Version: 3, Decision: want, Note: in.Note}, nil).Once()
		resp, err := r.HandlePutPageApproval(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, guest.ApprovalOutput{Version: 3, Decision: string(want), Note: in.Note}, resp.Response)
	}

	for cause, want := range map[error]resterrors.ErrorType{
		guests.ErrPageChanged:   resterrors.PageChanged,
		guests.ErrCannotApprove: resterrors.GuestCannotApprove,
		guests.ErrInvalidName:   resterrors.InvalidRequest,
		guests.ErrInvalidNote:   resterrors.InvalidRequest,
		guests.ErrNoteRequired:  resterrors.InvalidRequest,
	} {
		m.EXPECT().
			ApprovePage(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(documents.Approval{}, cause).
			Once()
		_, err := r.HandlePutPageApproval(t.Context(), in)
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, want, restErr.Type)
	}
}
