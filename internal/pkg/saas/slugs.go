package saas

import (
	"context"
	"errors"

	"busypeople.tech/server/internal/pkg/workspaces"
)

// SlugStatus tells whether a new workspace could take a slug.
type SlugStatus string

// The statuses of a slug.
const (
	// SlugFree: a new workspace could take it.
	SlugFree SlugStatus = "free"
	// SlugTaken: a workspace has it, or had it and waits for its purge.
	SlugTaken SlugStatus = "taken"
	// SlugReserved: the instance keeps it for itself.
	SlugReserved SlugStatus = "reserved"
	// SlugInvalid: it can't be a slug.
	SlugInvalid SlugStatus = "invalid"
)

// CheckSlug tells whether a new workspace could take a slug. It doesn't
// hold it: PutWorkspace can still return [workspaces.ErrUsedSlug].
func (i *Instance) CheckSlug(ctx context.Context, slug string) (SlugStatus, error) {
	err := i.workspaces.CheckSlug(ctx, slug)
	switch {
	case err == nil:
		return SlugFree, nil
	case errors.Is(err, workspaces.ErrUsedSlug):
		return SlugTaken, nil
	case errors.Is(err, workspaces.ErrReservedSlug): // an ErrInvalidSlug too
		return SlugReserved, nil
	case errors.Is(err, workspaces.ErrInvalidSlug):
		return SlugInvalid, nil
	}
	return "", err
}
