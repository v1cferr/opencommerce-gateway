// Package api embeds the versioned public contracts so the gateway, its
// tests and future clients validate against the same bytes.
package api

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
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

// CompileOpenAPIV1 resolves a component schema of the REST contract, with the
// commerce schema that it refers to, ready to validate decoded JSON.
func CompileOpenAPIV1(component string) (*jsonschema.Resolved, error) {
	commerce, err := CommerceV1()
	if err != nil {
		return nil, err
	}
	var spec struct {
		Components struct {
			Schemas map[string]json.RawMessage `json:"schemas"`
		} `json:"components"`
	}
	var types struct {
		Defs map[string]json.RawMessage `json:"$defs"`
	}
	// Both sets of definitions go into one document, under names of their own.
	rest := bytes.ReplaceAll(openapiV1, []byte(`"../schemas/v1/commerce.schema.json#/$defs/`), []byte(`"#/$defs/v1.`))
	rest = bytes.ReplaceAll(rest, []byte(`"#/components/schemas/`), []byte(`"#/$defs/`))
	commerce = bytes.ReplaceAll(commerce, []byte(`"#/$defs/`), []byte(`"#/$defs/v1.`))
	if err := errors.Join(json.Unmarshal(rest, &spec), json.Unmarshal(commerce, &types)); err != nil {
		return nil, fmt.Errorf("openapi: %w", err)
	}
	defs := spec.Components.Schemas
	if _, ok := defs[component]; !ok {
		return nil, fmt.Errorf("openapi has no schema %q", component)
	}
	for name, d := range types.Defs {
		defs["v1."+name] = d
	}
	b, err := json.Marshal(map[string]any{"$ref": "#/$defs/" + component, "$defs": defs})
	if err != nil {
		return nil, err
	}
	var s jsonschema.Schema
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("openapi: %w", err)
	}
	return s.Resolve(nil)
}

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
