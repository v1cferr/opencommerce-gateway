package api_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/v1cferr/opencommerce-gateway/api"
	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

// Fixture names start with the document type: offer-* or product-*.
// Invalid fixtures also name the layer that must reject them:
// *-schema-* (the JSON Schema) or *-domain-* (Validate in Go, after the
// schema accepted the document).

type layers struct {
	schemas map[api.Document]*jsonschema.Resolved
}

func load(t *testing.T) layers {
	t.Helper()
	l := layers{schemas: map[api.Document]*jsonschema.Resolved{}}
	for _, d := range []api.Document{api.Offer, api.Product} {
		rs, err := api.CompileV1(d)
		if err != nil {
			t.Fatalf("compile %s: %v", d, err)
		}
		l.schemas[d] = rs
	}
	return l
}

func docOf(name string) api.Document {
	if strings.HasPrefix(name, "product-") {
		return api.Product
	}
	return api.Offer
}

func (l layers) schemaErr(doc api.Document, raw []byte) error {
	var instance any
	if err := json.Unmarshal(raw, &instance); err != nil {
		return err
	}
	return l.schemas[doc].Validate(instance)
}

// domainErr decodes strictly, so a field the schema allows but Go does not
// know fails here, and then applies the domain rules.
func domainErr(doc api.Document, raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if doc == api.Product {
		var p commerce.Product
		if err := dec.Decode(&p); err != nil {
			return nil, err
		}
		return p, p.Validate()
	}
	var o commerce.Offer
	if err := dec.Decode(&o); err != nil {
		return nil, err
	}
	return o, o.Validate()
}

func fixtures(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("schemas", "v1", "fixtures", dir, "*.json"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no %s fixtures (err=%v)", dir, err)
	}
	out := map[string][]byte{}
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		out[strings.TrimSuffix(filepath.Base(p), ".json")] = raw
	}
	return out
}

func TestValidFixtures(t *testing.T) {
	l := load(t)
	for name, raw := range fixtures(t, "valid") {
		t.Run(name, func(t *testing.T) {
			doc := docOf(name)
			if err := l.schemaErr(doc, raw); err != nil {
				t.Fatalf("schema rejected a valid fixture: %v", err)
			}
			v, err := domainErr(doc, raw)
			if err != nil {
				t.Fatalf("domain rejected a valid fixture: %v", err)
			}
			// Go -> JSON must still satisfy the schema: catches drift
			// between struct tags and the contract.
			again, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			if err := l.schemaErr(doc, again); err != nil {
				t.Fatalf("re-encoded document breaks the schema: %v\n%s", err, again)
			}
		})
	}
}

func TestInvalidFixtures(t *testing.T) {
	l := load(t)
	for name, raw := range fixtures(t, "invalid") {
		t.Run(name, func(t *testing.T) {
			doc := docOf(name)
			schemaErr := l.schemaErr(doc, raw)
			switch {
			case strings.Contains(name, "-schema-"):
				if schemaErr == nil {
					t.Fatal("schema accepted a fixture it must reject")
				}
			case strings.Contains(name, "-domain-"):
				if schemaErr != nil {
					t.Fatalf("expected the schema to accept it so the domain rule is exercised: %v", schemaErr)
				}
				if _, err := domainErr(doc, raw); err == nil {
					t.Fatal("domain accepted a fixture it must reject")
				}
			default:
				t.Fatal("invalid fixture name must contain -schema- or -domain-")
			}
		})
	}
}

func TestCompileUnknownDocument(t *testing.T) {
	if _, err := api.CompileV1("service"); err == nil {
		t.Fatal("services are a future domain and have no v1 schema")
	}
}
