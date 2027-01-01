package projects

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	docsModule "busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	docsResource "busypeople.tech/server/internal/pkg/rest/resources/documents"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

// createDescription creates the description document of a task or
// milestone of `project` in `tx`, with `content` (a ProseMirror doc) or
// `markdown` (Markdown, its field description_markdown), either of which
// may be empty, as its first version. Returns its id.
func (r *Resources) createDescription(
	ctx context.Context,
	workspace, project types.IDV7,
	profile docsModule.Profile,
	content json.RawMessage,
	markdown string,
	actor types.IDV7,
	tx pgx.Tx,
) (types.IDV7, error) {
	var blocks []docsModule.NewBlock
	if len(content) > 0 || markdown != "" {
		var err error
		blocks, err = docsResource.RichText(
			ctx,
			r.documents,
			workspace,
			content,
			markdown,
			"description_markdown",
			false,
		)
		if err != nil {
			return types.IDV7{}, descriptionError(ctx, err)
		}
	}
	d, err := r.documents.CreateDescription(ctx, project, profile, &actor, tx)
	if err != nil {
		return types.IDV7{}, fmt.Errorf("failed to create description: %w", err)
	}
	if len(blocks) == 0 {
		return d.ID, nil
	}
	_, err = r.documents.CreateVersion(ctx, docsModule.CreateVersionParams{
		Document: d.ID, Blocks: blocks, Actor: &actor,
	}, tx)
	if restErr := docsResource.FileError(ctx, err); restErr != nil {
		return types.IDV7{}, restErr
	}
	if errors.Is(err, docsModule.ErrInvalidBlock) {
		return types.IDV7{}, resterrors.NewInvalidRequest(locale.Get(ctx).Get("invalid document block"))
	}
	if err != nil {
		return types.IDV7{}, fmt.Errorf("failed to save description: %w", err)
	}
	return d.ID, nil
}

// descriptionError maps the errors of a description's content.
func descriptionError(ctx context.Context, err error) error {
	if restErr := docsResource.MarkdownError(ctx, err, "description_markdown"); restErr != nil {
		return restErr
	}
	if restErr := docsResource.ContentError(ctx, err); restErr != nil {
		return restErr
	}
	return fmt.Errorf("failed to read the description: %w", err)
}
