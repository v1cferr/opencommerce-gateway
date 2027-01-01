package mcpserver

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/v1cferr/opencommerce-gateway/api"
	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
	"github.com/v1cferr/opencommerce-gateway/internal/federation"
	"github.com/v1cferr/opencommerce-gateway/internal/provider"
	"github.com/v1cferr/opencommerce-gateway/internal/service"
)

// carton is a shop that has cream only in a carton.
type carton struct{}

func (carton) Search(ctx context.Context, q provider.SearchQuery) (federation.Result, error) {
	res, err := fakeSearch{}.Search(ctx, q)
	o := &res.Offers[0]
	title := commerce.Known(commerce.StatusVerified, "Creme de Leite Aurora Caixinha 200g", "e1")
	o.Title, o.Stock = &title, commerce.Known(commerce.StatusVerified, commerce.StockInStock, "e1")
	return res, err
}

// The tool takes the example, and answers with what the REST contract says.
func TestPlanBasketOverMCP(t *testing.T) {
	svc := newService()
	svc.Searcher = carton{}
	cs := connect(t, New(svc, "test"))
	raw, err := os.ReadFile("../../examples/mcp-client/basket.json")
	if err != nil {
		t.Fatal(err)
	}
	contract, err := api.CompileOpenAPIV1("BasketOutput")
	if err != nil {
		t.Fatal(err)
	}
	plan := func(list string) (out service.BasketOutput) {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "plan_basket", Arguments: json.RawMessage(list)})
		if err != nil || res.IsError {
			t.Fatalf("%v %+v", err, res)
		}
		if err := contract.Validate(res.StructuredContent); err != nil {
			t.Errorf("the contract refuses the answer: %v", err)
		}
		b, _ := json.Marshal(res.StructuredContent)
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	out := plan(string(raw))
	if out.Best != nil || len(out.Markets) > 0 || len(out.ToApprove) != 1 || !slices.Contains(out.Caveats, service.CaveatTerms) || !slices.Contains(out.Caveats, service.CaveatSubstitute) {
		t.Errorf("%+v, %+v, %q", out.Markets, out.ToApprove, out.Caveats)
	}
	out = plan(strings.Replace(string(raw), `"why"`, `"approved": true, "why"`, 1))
	if len(out.Markets) != 1 || !out.Markets[0].Substitutes || out.Markets[0].Total != nil || len(out.Markets[0].Problems) == 0 {
		t.Errorf("%+v", out.Markets)
	}

	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "plan_basket", Arguments: map[string]any{"needs": []any{}}})
	if err != nil || !res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, "400") {
		t.Errorf("an empty list: %v %+v", err, res)
	}
}

// The tool and the REST contract take the same fields.
func TestPlanBasketInputIsTheSameInBoth(t *testing.T) {
	type schema struct {
		Ref        string             `json:"$ref"`
		Required   []string           `json:"required"`
		Properties map[string]*schema `json:"properties"`
		Items      *schema            `json:"items"`
	}
	var spec struct {
		Components struct {
			Schemas map[string]*schema `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(api.OpenAPIV1(), &spec); err != nil {
		t.Fatal(err)
	}
	tools, err := connect(t, New(newService(), "test")).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(tools.Tools, func(x *mcp.Tool) bool { return x.Name == "plan_basket" })
	if i < 0 {
		t.Fatal("there is no tool")
	}
	var tool schema
	b, _ := json.Marshal(tools.Tools[i].InputSchema)
	if err := json.Unmarshal(b, &tool); err != nil {
		t.Fatal(err)
	}
	var same func(path string, a, b *schema)
	same = func(path string, a, b *schema) {
		if name, ok := strings.CutPrefix(b.Ref, "#/components/schemas/"); ok {
			b = spec.Components.Schemas[name]
		}
		if a.Items != nil && b.Items != nil {
			same(path+"[]", a.Items, b.Items)
			return
		}
		ka, kb := slices.Sorted(maps.Keys(a.Properties)), slices.Sorted(maps.Keys(b.Properties))
		if !slices.Equal(ka, kb) {
			t.Errorf("%s: the tool has %q, and REST %q", path, ka, kb)
			return
		}
		for _, k := range a.Required {
			if !slices.Contains(b.Required, k) {
				t.Errorf("%s: the tool requires %q, and REST does not", path, k)
			}
		}
		for _, k := range ka {
			same(path+"."+k, a.Properties[k], b.Properties[k])
		}
	}
	same("list", &tool, &schema{Ref: "#/components/schemas/BasketInput"})
}
