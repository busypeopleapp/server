package viaapprest

import (
	"strings"

	"busypeople.tech/server/pkg/types"
)

// LogoVersionLength is how much of a logo's hash versions its URL.
const LogoVersionLength = 16

// ViaAppOutput is the AI app a content was written with, through the MCP
// server, acting as a member.
type ViaAppOutput struct {
	ID      *types.IDV7 `json:"id"       description:"The app's OAuth client; null once the app is gone from the server"`
	Name    string      `json:"name"     description:"The app's name when the content was written"`
	LogoURI *string     `json:"logo_uri" description:"The app's logo, served by the API (GET /oauth/clients/{id}/logo, its v parameter changing with the logo); null when it has no usable logo"`
}

// ClientLogoURI is the URL of the logo of an OAuth client on the API,
// versioned by its hash.
func ClientLogoURI(publicURL string, client types.IDV7, hash string) string {
	return strings.TrimSuffix(publicURL, "/") + "/oauth/clients/" + client.String() + "/logo?v=" +
		hash[:min(len(hash), LogoVersionLength)]
}
