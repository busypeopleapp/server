package settings

import (
	"busypeople.tech/server/internal/pkg/rest/middlewares/auth"
	"busypeople.tech/server/internal/pkg/rest/route"
)

// InputGet is the input for listing settings with optional filters.
type InputGet struct {
	auth.AuthenticatedInstanceAdmin
	route.PaginationInput

	Categories   []string `description:"Categories to filter on"                                        query:"categories"`
	Search       string   `description:"Filter settings containing string in key, title or description" query:"search"`
	OnlyModified bool     `description:"Only return modified settings"                                  query:"only_modified"`
}

// InputGetKey is the input for retrieving a single setting by key.
type InputGetKey struct {
	auth.AuthenticatedInstanceAdmin

	Name      string `path:"key" validate:"min=3,max=255" description:"Key of the setting to get" example:"common.insecure_mode"`
	Sensitive bool   `                                    description:"Reveal sensitive value"                                   query:"sensitive"`
}

// InputPatchKey is the input for updating a setting value by key.
type InputPatchKey struct {
	auth.AuthenticatedInstanceAdmin

	Name  string `path:"key" validate:"min=3,max=255" description:"Key of the setting to set" example:"common.insecure_mode"`
	Value string `                                    description:"New value as string"       example:"false"                json:"value"`
}

// InputGetCategories is the input for listing all setting categories.
type InputGetCategories struct {
	auth.AuthenticatedInstanceAdmin
}

// InputGetPublic is the input for listing public settings.
type InputGetPublic struct {
	auth.MaybeAuthenticatedUser
}
