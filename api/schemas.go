// Package api embeds the versioned public contracts so the gateway, its
// tests and future clients validate against the same bytes.
package api

import (
	"embed"
	"encoding/json"
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"
)

//go:embed schemas/v1/*.json
var schemas embed.FS

//go:embed openapi/v1.json
var openapiV1 []byte

// OpenAPIV1 returns the v1 REST contract. Its response schemas reference
// the v1 commerce schema by relative path.
func OpenAPIV1() []byte { return openapiV1 }

// Document names a top-level definition in the v1 commerce schema.
type Document string

const (
	Product Document = "product"
	Offer   Document = "offer"
)

// CommerceV1 returns the raw v1 commerce schema.
func CommerceV1() ([]byte, error) {
	return schemas.ReadFile("schemas/v1/commerce.schema.json")
}

// CompileV1 resolves the v1 schema with doc as its root, ready to validate
// decoded JSON (map[string]any).
func CompileV1(doc Document) (*jsonschema.Resolved, error) {
	raw, err := CommerceV1()
	if err != nil {
		return nil, err
	}
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, fmt.Errorf("commerce schema: %w", err)
	}
	defs, _ := root["$defs"].(map[string]any)
	if _, ok := defs[string(doc)]; !ok {
		return nil, fmt.Errorf("commerce schema has no definition %q", doc)
	}
	root["$ref"] = "#/$defs/" + string(doc)
	b, err := json.Marshal(root)
	if err != nil {
		return nil, err
	}
	var s jsonschema.Schema
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("commerce schema: %w", err)
	}
	return s.Resolve(nil)
}
