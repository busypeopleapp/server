package documents

import (
	"context"
	"encoding/json"
	"errors"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

// MaxMarkdownSize is the largest Markdown a rich text field takes, in
// bytes; its validate tags repeat it.
const MaxMarkdownSize = docsModule.MaxImportSize

// RichText reads a rich text sent as a ProseMirror doc (content), or in
// Markdown (markdown, when set), for the field named field. Markdown that
// shows nothing is refused when required. Returns the converter's and
// [docsModule.ParseProseMirror]'s errors, for the caller's mapper, and a
// REST error for the Markdown it refuses.
func RichText(
	ctx context.Context,
	converter MarkdownConverter,
	workspace types.IDV7,
	content json.RawMessage,
	markdown, field string,
	required bool,
) ([]docsModule.NewBlock, error) {
	if markdown == "" {
		return docsModule.ParseProseMirror(content)
	}
	blocks, err := converter.MarkdownBlocks(ctx, workspace, markdown)
	if err != nil {
		if restErr := MarkdownError(ctx, err, field); restErr != nil {
			return nil, restErr
		}
		return nil, err
	}
	if required && len(blocks) == 0 {
		restErr := resterrors.NewInvalidRequest()
		restErr.FieldError(field, locale.Get(ctx).Get("the Markdown shows nothing"))
		return nil, restErr
	}
	return blocks, nil
}

// MarkdownError maps the errors of a rich text written in Markdown, in
// the field named field; nil for any other error.
func MarkdownError(ctx context.Context, err error, field string) *resterrors.Error {
	var restErr *resterrors.Error
	switch {
	case errors.As(err, &restErr):
		return restErr
	case errors.Is(err, docsModule.ErrInvalidImport):
		restErr = resterrors.NewInvalidRequest()
		restErr.FieldError(field, locale.Get(ctx).Get("at most 1 MiB"))
		return restErr
	case errors.Is(err, docsModule.ErrVersionConflict):
		return resterrors.NewPageChanged()
	case errors.Is(err, docsModule.ErrLiveEditing):
		return resterrors.NewPageLiveEdited()
	}
	return nil
}

// markdownError maps the errors of a rich text written in Markdown, in
// the markdown field, and the other errors of documents.
func markdownError(ctx context.Context, err error) error {
	if restErr := MarkdownError(ctx, err, "markdown"); restErr != nil {
		return restErr
	}
	return documentError(ctx, err)
}
