package storages

import (
	"encoding/json"

	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/internal/pkg/storage/storer"
	"busypeople.tech/server/pkg/types"
)

// ListInput is the input for listing and searching storages.
type ListInput struct {
	auth.AuthenticatedInstanceAdmin
	route.PaginationInput

	Name      string `query:"name"       description:"Search storages by name"`
	Type      string `query:"type"       description:"Filter by storage type"              validate:"omitempty,oneof=local s3 azblob"`
	Order     string `query:"order"      description:"Sort order: updated (default), name" validate:"omitempty,oneof=updated name"    default:"updated"`
	OrderDesc bool   `query:"order_desc"`
}

// GetInput is the input for retrieving a storage by its identifier.
type GetInput struct {
	auth.AuthenticatedInstanceAdmin

	ID        types.IDV7 `path:"id" description:"Identifier of the storage"`
	Sensitive bool       `          description:"Reveal sensitive values: the settings hold the secrets in clear (the S3 secret_key, the Azure Blob account_key) instead of redacting them" query:"sensitive"`
}

// PostLocalInput is the input for creating a new local-filesystem storage.
type PostLocalInput struct {
	auth.AuthenticatedInstanceAdmin

	Name     string               `json:"name"     validate:"required,min=1,max=128" description:"Storage display name"`
	Settings storer.LocalSettings `json:"settings"                                   description:"Local-driver settings"`
}

// PostS3Input is the input for creating a new S3 storage.
type PostS3Input struct {
	auth.AuthenticatedInstanceAdmin

	Name     string            `json:"name"     validate:"required,min=1,max=128" description:"Storage display name"`
	Settings storer.S3Settings `json:"settings"                                   description:"S3-driver settings"`
}

// PostAzureBlobInput is the input for creating a new Azure Blob storage.
type PostAzureBlobInput struct {
	auth.AuthenticatedInstanceAdmin

	Name     string                   `json:"name"     validate:"required,min=1,max=128" description:"Storage display name"`
	Settings storer.AzureBlobSettings `json:"settings"                                   description:"Azure Blob driver settings: account_url, container, and account_key for Azurite only"`
}

// PatchInput is the input for updating a storage.
//
// Settings, when provided, must match the storage's existing type — the
// driver type itself is immutable. The body is forwarded verbatim to the
// driver's settings parser, so secrets that are not re-sent are not
// preserved: callers must include every field they want to keep.
type PatchInput struct {
	auth.AuthenticatedInstanceAdmin

	ID       types.IDV7      `path:"id" description:"Identifier of the storage"`
	Name     *string         `          description:"Storage display name"                               json:"name,omitzero"     validate:"omitempty,min=1,max=128"`
	Settings json.RawMessage `          description:"Driver-specific settings (must match storage type)" json:"settings,omitzero"`
}

// DeleteInput is the input for deleting a storage.
type DeleteInput struct {
	auth.AuthenticatedInstanceAdmin

	ID types.IDV7 `path:"id" description:"Identifier of the storage"`
}

// PutDefaultInput is the input for promoting a storage to the instance default.
type PutDefaultInput struct {
	auth.AuthenticatedInstanceAdmin

	ID types.IDV7 `path:"id" description:"Identifier of the storage"`
}

// PostValidateInput is the input for validating driver settings without
// persisting anything. Used by the admin UI's "Validate settings" button.
type PostValidateInput struct {
	auth.AuthenticatedInstanceAdmin

	Type     string          `json:"type"     validate:"required,oneof=local s3 azblob" description:"Storage driver type"`
	Settings json.RawMessage `json:"settings" validate:"required"                       description:"Driver-specific settings to validate"`
}
