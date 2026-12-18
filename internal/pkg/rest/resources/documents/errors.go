package documents

import (
	"context"
	"errors"
	"fmt"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
)

// ContentError maps an invalid ProseMirror content to an
// InvalidDocumentContent REST error: its details tell what is wrong, then
// where (the path of the node, as doc.content[3].content[0]); nil for any
// other error. The projects
// resource uses it for inline task and milestone descriptions too.
func ContentError(ctx context.Context, err error) *resterrors.Error {
	var contentErr *docsModule.ContentError
	if !errors.As(err, &contentErr) {
		return nil
	}
	loc := locale.Get(ctx)
	var msg string
	switch contentErr.Problem {
	case docsModule.ContentMissing:
		msg = loc.Get("content is required")
	case docsModule.ContentNotJSON:
		msg = loc.Get("invalid ProseMirror doc JSON")
	case docsModule.ContentNotDoc:
		msg = loc.Get("content must be a ProseMirror doc node")
	case docsModule.ContentInvalidBlock:
		msg = loc.Get("invalid ProseMirror block")
	case docsModule.ContentUnknownBlock:
		msg = fmt.Sprintf("%s: %q", loc.Get("unsupported block type"), contentErr.Value)
	case docsModule.ContentInvalidID:
		msg = fmt.Sprintf("%s: %q", loc.Get("invalid block id"), contentErr.Value)
	case docsModule.ContentUnknownNode:
		msg = fmt.Sprintf("%s: %q", loc.Get("unknown node or mark type"), contentErr.Value)
	case docsModule.ContentNotAllowed:
		msg = fmt.Sprintf("%s: %q", loc.Get("not allowed in this document"), contentErr.Value)
	case docsModule.ContentInvalidChildren:
		msg = loc.Get("this node cannot hold this content")
	case docsModule.ContentInvalidAttr:
		msg = fmt.Sprintf("%s: %q", loc.Get("invalid attribute"), contentErr.Value)
	case docsModule.ContentInvalidText:
		msg = loc.Get("invalid text node")
	case docsModule.ContentPrivateMessage:
		msg = loc.Get("messages of private chats cannot be quoted in documents")
	}
	details := []string{msg}
	if contentErr.Path != "" {
		details = append(details, contentErr.Path)
	} else if contentErr.Block >= 0 {
		// @gettext:%d is the position of a block in the document
		details[0] = fmt.Sprintf("%s (%s)", msg, loc.Get("block %d", contentErr.Block))
	}
	return resterrors.NewInvalidDocumentContent(details...)
}
