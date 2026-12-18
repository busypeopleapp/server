// Package thirdparty embeds the third party dependencies.
package thirdparty

import "embed"

// Swagger holds swagger sources.
//
//go:embed swagger
var Swagger embed.FS
