package api

import (
	"bytes"

	_ "embed"
)

// openAPIYAML and openAPIJSON are the document the client was generated
// from, written by make api-client with the routes of this version.
var (
	//go:embed openapi.yaml
	openAPIYAML []byte
	//go:embed openapi.json
	openAPIJSON []byte
)

// OpenAPI returns the OpenAPI 3 document of the API, in YAML: the one this
// client was generated from, its info.version this package's [Version].
// Each call returns a copy.
func OpenAPI() []byte {
	return bytes.Clone(openAPIYAML)
}

// OpenAPIJSON returns the same document as [OpenAPI], as compact JSON,
// faster to decode, its routes and fields in the same order. Each call
// returns a copy.
func OpenAPIJSON() []byte {
	return bytes.Clone(openAPIJSON)
}
