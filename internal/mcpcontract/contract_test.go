package mcpcontract

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	input = `{"type":"object","additionalProperties":false,"required":["query"],"properties":{
		"query":{"type":"string","description":"what to look for"},
		"limit":{"type":["integer","null"]},
		"needs":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["name"],"properties":{"name":{"type":"string"}}}},
		"basis":{"type":"string","enum":["item","delivered"]}}}`
	output = `{"type":"object","additionalProperties":false,"required":["offers","description"],"properties":{
		"description":{"type":"string"},
		"offers":{"type":["null","array"],"items":{"type":"object","additionalProperties":false,"required":["id"],"properties":{"id":{"type":"string"},"price":{"type":"integer"}}}},
		"verdicts":{"type":"object","additionalProperties":{"type":"string"}}}}`
)

func tool(t *testing.T, in, out string, change func(*mcp.Tool)) Contract {
	t.Helper()
	no := false
	x := &mcp.Tool{
		Name: "search", InputSchema: json.RawMessage(in), OutputSchema: json.RawMessage(out),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, DestructiveHint: &no, OpenWorldHint: &no},
	}
	if change != nil {
		change(x)
	}
	c, err := Of("1.0", []*mcp.Tool{x})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestFieldsAreWrittenByPath(t *testing.T) {
	got := tool(t, input, output, nil)
	b, err := Write(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"query": "string required"`, `"limit": "integer|null"`, `"needs[].name": "string required"`,
		`"basis": "string {\"enum\":[\"item\",\"delivered\"]}"`,
		// A field may be named as a keyword of JSON Schema is.
		`"description": "string required"`, `"offers": "array|null required"`, `"offers[].id": "string required"`, `"verdicts{}": "string"`,
	} {
		if !strings.Contains(string(b), want) {
			t.Errorf("no %s in\n%s", want, b)
		}
	}
	if strings.Contains(string(b), "what to look for") {
		t.Error("a description is in the contract")
	}
	back, err := Read(b)
	if err != nil || !reflect.DeepEqual(back, got) {
		t.Errorf("read back: %v\n%+v\n%+v", err, back, got)
	}
}

func TestDiff(t *testing.T) {
	rename := func(x *mcp.Tool) { x.Name = "find" }
	yes := true
	for name, tc := range map[string]struct {
		in, out  [2]string // replaced in the schemas
		change   func(*mcp.Tool)
		changes  int
		breaking bool
	}{
		"nothing":                       {},
		"another description":           {in: [2]string{"what to look for", "words"}},
		"tool renamed":                  {change: rename, changes: 2, breaking: true},
		"no longer only reads":          {change: func(x *mcp.Tool) { x.Annotations.ReadOnlyHint = false }, changes: 1, breaking: true},
		"now destroys":                  {change: func(x *mcp.Tool) { x.Annotations.DestructiveHint = &yes }, changes: 1, breaking: true},
		"now reaches others":            {change: func(x *mcp.Tool) { x.Annotations.OpenWorldHint = &yes }, changes: 1, breaking: true},
		"no longer the same when asked": {change: func(x *mcp.Tool) { x.Annotations.IdempotentHint = false }, changes: 1, breaking: true},
		"no hints at all":               {change: func(x *mcp.Tool) { x.Annotations = nil }, changes: 4, breaking: true},

		"input: new and optional":      {in: [2]string{`"limit":`, `"cep":{"type":"string"},"limit":`}, changes: 1},
		"input: new and required":      {in: [2]string{`"required":["query"],"properties":{`, `"required":["query","cep"],"properties":{"cep":{"type":"string"},`}, changes: 1, breaking: true},
		"input: optional, with a must": {in: [2]string{`"limit":`, `"to":{"type":"object","additionalProperties":false,"required":["cep"],"properties":{"cep":{"type":"string"}}},"limit":`}, changes: 1},
		"input: must in a list":        {in: [2]string{`"required":["name"],"properties":{`, `"required":["name","n"],"properties":{"n":{"type":"integer"},`}, changes: 1, breaking: true},
		"input: renamed":               {in: [2]string{`"limit"`, `"max"`}, changes: 2, breaking: true},
		"input: now required":          {in: [2]string{`["query"]`, `["query","limit"]`}, changes: 1, breaking: true},
		"input: no longer required":    {in: [2]string{`"required":["query"],`, ``}, changes: 1},
		"input: fewer types":           {in: [2]string{`["integer","null"]`, `"integer"`}, changes: 1, breaking: true},
		"input: more types":            {in: [2]string{`"query":{"type":"string"`, `"query":{"type":["string","null"]`}, changes: 1},
		"input: any type":              {in: [2]string{`"query":{"type":"string"`, `"query":{"title":"x"`}, changes: 1},
		"input: other values":          {in: [2]string{`["item","delivered"]`, `["item"]`}, changes: 1, breaking: true},
		"input: a new bound":           {in: [2]string{`"query":{`, `"query":{"maxLength":5,`}, changes: 1, breaking: true},
		"input: a bound is gone":       {in: [2]string{`,"enum":["item","delivered"]`, ``}, changes: 1},
		"input: takes other fields":    {in: [2]string{`"additionalProperties":false,"required":["query"]`, `"required":["query"]`}, changes: 1},

		"output: new field":            {out: [2]string{`"price":`, `"stock":{"type":"string"},"price":`}, changes: 1},
		"output: field is gone":        {out: [2]string{`,"price":{"type":"integer"}`, ``}, changes: 1, breaking: true},
		"output: map has a new name":   {out: [2]string{`"verdicts"`, `"votes"`}, changes: 2, breaking: true},
		"output: may be left out":      {out: [2]string{`"required":["id"],`, ``}, changes: 1, breaking: true},
		"output: new and always there": {out: [2]string{`["id"],"properties":{`, `["id","n"],"properties":{"n":{"type":"integer"},`}, changes: 1},
		"output: new bound":            {out: [2]string{`"price":{`, `"price":{"minimum":0,`}, changes: 1},
		"output: in a map, the same":   {out: [2]string{`"additionalProperties":{"type":"string"}`, `"properties":{"k":{"type":"string"}},"additionalProperties":{"type":"string"}`}, changes: 1},
		"output: in a map, another":    {out: [2]string{`"additionalProperties":{"type":"string"}`, `"properties":{"k":{"type":"integer"}},"additionalProperties":{"type":"string"}`}, changes: 1, breaking: true},
		"input: a wider number":        {in: [2]string{`["integer","null"]`, `["number","null"]`}, changes: 1},
		"output: always there":         {out: [2]string{`["id"]`, `["id","price"]`}, changes: 1},
		"output: another type":         {out: [2]string{`"integer"`, `"number"`}, changes: 1, breaking: true},
		"output: may be null":          {out: [2]string{`"price":{"type":"integer"`, `"price":{"type":["integer","null"]`}, changes: 1, breaking: true},
		"output: never null":           {out: [2]string{`["null","array"]`, `"array"`}, changes: 1},
		"output: map of other things":  {out: [2]string{`"additionalProperties":{"type":"string"}`, `"additionalProperties":{"type":"integer"}`}, changes: 1, breaking: true},
	} {
		t.Run(name, func(t *testing.T) {
			in, out := input, output
			for _, x := range []struct {
				s *string
				r [2]string
			}{{&in, tc.in}, {&out, tc.out}} {
				if x.r[0] != "" && !strings.Contains(*x.s, x.r[0]) {
					t.Fatalf("%q is not in the schema", x.r[0])
				}
				*x.s = strings.Replace(*x.s, x.r[0], x.r[1], 1)
			}
			from, to := tool(t, input, output, nil), tool(t, in, out, tc.change)
			got := Diff(from, to)
			breaking := false
			for _, c := range got {
				breaking = breaking || c.Breaking
			}
			if len(got) != tc.changes || breaking != tc.breaking {
				t.Errorf("breaking %t, want %t, %d changes: %v", breaking, tc.breaking, tc.changes, got)
			}
			for version, ok := range map[string]bool{"1.0": tc.changes == 0, "1.1": !tc.breaking, "2.0": true, "0.9": false, "1": false} {
				to.Version = version
				if err := CheckVersion(from, to); (err == nil) != ok {
					t.Errorf("version %s: %v", version, err)
				}
			}
		})
	}
}

func TestVersionDoesNotGoBack(t *testing.T) {
	from, to := tool(t, input, output, nil), tool(t, input, output, nil)
	from.Version = "2.3"
	for version, ok := range map[string]bool{"2.3": true, "2.2": false, "1.9": false, "3.0": true} {
		to.Version = version
		if err := CheckVersion(from, to); (err == nil) != ok {
			t.Errorf("%s: %v", version, err)
		}
	}
}

func TestWhatIsNotAContract(t *testing.T) {
	for _, s := range []string{`{}`, `{"version":"1.0","tools":{}}`, `{"version":"x","tools":{"a":{}}}`, `{"version":"1.0","tool":{}}`, `{"version":"1.0","tools":{"a":{"input":{"q":""}}}}`, `{"version":"1.0","tools":{"a":{"input":{"q":"string needed"}}}}`} {
		if _, err := Read([]byte(s)); err == nil {
			t.Errorf("%s was read", s)
		}
	}
	for _, s := range []string{`{"type":"string"}`, `{"type":"object","anyOf":[]}`, `{"type":"object","properties":{"a.b":{}}}`, `[]`,
		// Something would be lost, and a change of it not seen.
		`{"type":"object","properties":{"a":{"properties":{"b":{"type":"string"}}}}}`, `{"type":"object","properties":{"a":{"items":{"type":"string"}}}}`,
		`{"type":"object","properties":{"a":false}}`, `{"type":"object","required":["a"]}`} {
		if _, err := Of("1.0", []*mcp.Tool{{Name: "x", InputSchema: json.RawMessage(s)}}); err == nil {
			t.Errorf("%s was taken", s)
		}
	}
}
