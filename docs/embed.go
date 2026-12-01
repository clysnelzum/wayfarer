package docs

import _ "embed"

// OpenAPISpec holds the embedded OpenAPI 3.1 specification JSON.
//
//go:embed openapi.json
var OpenAPISpec []byte
