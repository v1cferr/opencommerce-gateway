// Package mcpcontract keeps what the MCP tools promise to their clients in a
// form that a person can review and two versions of which can be compared. An
// incompatible change breaks clients and lists of allowed tools that nobody
// here can see, so it has to be found before it is merged.
package mcpcontract

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Contract is what the tools of a server promise. Descriptions are not in it:
// they may be made better at any time.
type Contract struct {
	// Version is MAJOR.MINOR. See CheckVersion.
	Version string          `json:"version"`
	Tools   map[string]Tool `json:"tools"`
}

// Tool is one tool. The names of the hints are those of MCP.
type Tool struct {
	ReadOnly    bool   `json:"readOnlyHint"`
	Destructive bool   `json:"destructiveHint"`
	Idempotent  bool   `json:"idempotentHint"`
	OpenWorld   bool   `json:"openWorldHint"`
	Input       Fields `json:"input"`
	Output      Fields `json:"output"`
}

// Fields are the fields of an object by path: "offers[].id" is in each element
// of a list, and "assessments{}.verdict" in each value of a map. A "{}" of
// any type says that fields that are not listed may be there.
type Fields map[string]Field

// Field is one of them. In JSON it is a text, such as "array|null required".
type Field struct {
	Types    []string // sorted; "any" alone is every type
	Required bool     // where the object that holds it is there
	Rest     string   // other keywords of JSON Schema, as JSON
}

func (f Field) String() string {
	s := strings.Join(f.Types, "|")
	if f.Required {
		s += " required"
	}
	if f.Rest != "" {
		s += " " + f.Rest
	}
	return s
}

// MarshalText is String.
func (f Field) MarshalText() ([]byte, error) { return []byte(f.String()), nil }

// UnmarshalText reads what String writes.
func (f *Field) UnmarshalText(b []byte) error {
	types, rest, _ := strings.Cut(string(b), " ")
	if types == "" {
		return errors.New("a field without a type")
	}
	*f = Field{Types: strings.Split(types, "|")}
	if rest == "required" || strings.HasPrefix(rest, "required ") {
		f.Required, rest = true, strings.TrimPrefix(strings.TrimPrefix(rest, "required"), " ")
	}
	if f.Rest = rest; rest != "" && !json.Valid([]byte(rest)) {
		return fmt.Errorf("%q is not a field", b)
	}
	return nil
}

// Of is the contract of tools, as a server lists them.
func Of(version string, tools []*mcp.Tool) (Contract, error) {
	c := Contract{Version: version, Tools: map[string]Tool{}}
	for _, t := range tools {
		in, err := flatten(t.InputSchema)
		if err != nil {
			return c, fmt.Errorf("input of %s: %w", t.Name, err)
		}
		out, err := flatten(t.OutputSchema)
		if err != nil {
			return c, fmt.Errorf("output of %s: %w", t.Name, err)
		}
		a := cmp.Or(t.Annotations, &mcp.ToolAnnotations{})
		// A hint that is left out means the worst.
		c.Tools[t.Name] = Tool{
			ReadOnly: a.ReadOnlyHint, Idempotent: a.IdempotentHint,
			Destructive: a.DestructiveHint == nil || *a.DestructiveHint,
			OpenWorld:   a.OpenWorldHint == nil || *a.OpenWorldHint,
			Input:       in, Output: out,
		}
	}
	return c, nil
}

func flatten(schema any) (Fields, error) {
	f := Fields{}
	if schema == nil {
		return f, nil
	}
	b, err := json.Marshal(schema)
	if err != nil {
		return nil, err
	}
	var s map[string]any
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("the schema is not an object: %w", err)
	}
	root, err := f.add("", s, false)
	if err != nil {
		return nil, err
	}
	if !slices.Equal(root.Types, []string{"object"}) || root.Rest != "" {
		return nil, fmt.Errorf("the schema is %q and not only an object", root)
	}
	return f, nil
}

// add writes what is under path, and returns the field at path itself.
func (f Fields) add(path string, s map[string]any, required bool) (Field, error) {
	self := Field{Types: []string{"any"}, Required: required}
	switch t := s["type"].(type) {
	case string:
		self.Types = []string{t}
	case []any:
		self.Types = nil
		for _, x := range t {
			self.Types = append(self.Types, fmt.Sprint(x))
		}
		slices.Sort(self.Types)
	}
	// What says something of its fields has to say that it is an object, or they
	// would be lost here.
	for key, kind := range map[string]string{"properties": "object", "required": "object", "additionalProperties": "object", "items": "array"} {
		if _, ok := s[key]; ok && !slices.Contains(self.Types, kind) {
			return self, fmt.Errorf("%q has %s and is not an %s", path, key, kind)
		}
	}
	child := func(at string, v any, required bool) error {
		sub, ok := v.(map[string]any)
		if v == false {
			return fmt.Errorf("%s accepts nothing", at)
		}
		if !ok { // true, or nothing said
			sub = nil
		}
		x, err := f.add(at, sub, required)
		f[at] = x
		return err
	}
	if slices.Contains(self.Types, "object") {
		must, _ := s["required"].([]any)
		props, _ := s["properties"].(map[string]any)
		for _, name := range must {
			if _, ok := props[fmt.Sprint(name)]; !ok {
				return self, fmt.Errorf("%q needs %v, and does not say what it is", path, name)
			}
		}
		for name, v := range props {
			if name == "" || strings.ContainsAny(name, ".[]{} ") {
				return self, fmt.Errorf("a field is named %q", name)
			}
			at := name
			if path != "" {
				at = path + "." + name
			}
			if err := child(at, v, slices.Contains(must, any(name))); err != nil {
				return self, err
			}
		}
		if more := s["additionalProperties"]; more != false {
			if err := child(path+"{}", more, false); err != nil {
				return self, err
			}
		}
	}
	if slices.Contains(self.Types, "array") {
		if err := child(path+"[]", s["items"], false); err != nil {
			return self, err
		}
	}
	rest := maps.Clone(s)
	for _, k := range []string{"type", "properties", "required", "additionalProperties", "items", "title", "description", "examples", "$schema"} {
		delete(rest, k)
	}
	if len(rest) > 0 {
		b, err := json.Marshal(rest) // sorts the keys
		if err != nil {
			return self, err
		}
		self.Rest = string(b)
	}
	return self, nil
}

// Change is one difference between two contracts.
type Change struct {
	Tool, What string
	// Breaking is for what can stop a client that worked before.
	Breaking bool
}

func (c Change) String() string {
	s := "compatible  "
	if c.Breaking {
		s = "INCOMPATIBLE"
	}
	return fmt.Sprintf("%s  %s: %s", s, c.Tool, c.What)
}

// Diff says what a client of from finds changed in to.
func Diff(from, to Contract) (out []Change) {
	names := maps.Clone(from.Tools)
	maps.Copy(names, to.Tools)
	for _, name := range slices.Sorted(maps.Keys(names)) {
		a, had := from.Tools[name]
		b, has := to.Tools[name]
		add := func(breaking bool, format string, args ...any) {
			out = append(out, Change{name, fmt.Sprintf(format, args...), breaking})
		}
		switch {
		case !has:
			add(true, "the tool is gone")
			continue
		case !had:
			add(false, "new tool")
			continue
		}
		// Clients decide from these whether to ask the person first.
		for _, h := range []struct {
			name    string
			safe    bool
			was, is bool
		}{
			{"readOnlyHint", true, a.ReadOnly, b.ReadOnly},
			{"destructiveHint", false, a.Destructive, b.Destructive},
			{"idempotentHint", true, a.Idempotent, b.Idempotent},
			{"openWorldHint", false, a.OpenWorld, b.OpenWorld},
		} {
			if h.was != h.is {
				add(h.is != h.safe, "%s is now %t", h.name, h.is)
			}
		}
		a.Input.diff(b.Input, "input", true, add)
		a.Output.diff(b.Output, "output", false, add)
	}
	return out
}

func parent(path string) string {
	if p, ok := strings.CutSuffix(path, "[]"); ok {
		return p
	}
	if p, ok := strings.CutSuffix(path, "{}"); ok {
		return p
	}
	return path[:max(strings.LastIndexByte(path, '.'), 0)]
}

// diff compares what a client sends (input) or gets. A client may go on sending
// what it did, and finds in the answer all that it found before.
func (f Fields) diff(to Fields, side string, input bool, add func(bool, string, ...any)) {
	all := maps.Clone(f)
	maps.Copy(all, to)
	in := func(x Fields, path string) bool { _, ok := x[path]; return path == "" || ok }
	for _, path := range slices.Sorted(maps.Keys(all)) {
		if up := parent(path); !in(f, up) || !in(to, up) {
			continue // said of the field that holds it
		}
		a, had := f[path]
		b, has := to[path]
		switch {
		case !has:
			add(true, "%s %s is gone", side, path)
			continue
		case !had:
			breaking := input && b.Required
			// A map had this name already, with a value of the type of the map.
			if old, ok := f[parent(path)+"{}"]; ok {
				breaking = breaking || !fits(old, b, input) || !slices.Equal(old.Types, []string{"any"}) && !plain(b)
			}
			add(breaking, "%s %s is new: %s", side, path, b)
			continue
		}
		if a.String() == b.String() {
			continue
		}
		add(!fits(a, b, input), "%s %s was %q and is %q", side, path, a, b)
	}
}

// fits tells whether a client of a can go on with b: what is sent may be
// allowed more, and what comes back may not.
func fits(a, b Field, input bool) bool {
	less, more := a, b
	if !input {
		less, more = b, a
	}
	return within(less.Types, more.Types) && (less.Rest == more.Rest || more.Rest == "") && (less.Required || !more.Required)
}

// plain is for a value without fields of its own.
func plain(f Field) bool {
	return !slices.ContainsFunc(f.Types, func(t string) bool { return t == "object" || t == "array" || t == "any" })
}

func within(less, more []string) bool {
	if slices.Contains(more, "any") {
		return true
	}
	for _, t := range less {
		if !slices.Contains(more, t) && (t != "integer" || !slices.Contains(more, "number")) {
			return false
		}
	}
	return true
}

// CheckVersion refuses a version that does not tell clients what changed: an
// incompatible change needs a new major version, and any other a new minor one.
func CheckVersion(from, to Contract) error {
	a, minorA, err := parse(from.Version)
	if err != nil {
		return err
	}
	b, minorB, err := parse(to.Version)
	if err != nil {
		return err
	}
	changes := Diff(from, to)
	breaking := slices.ContainsFunc(changes, func(c Change) bool { return c.Breaking })
	switch {
	case b < a || b == a && minorB < minorA:
		return fmt.Errorf("version %s comes before %s", to.Version, from.Version)
	case breaking && b == a:
		return fmt.Errorf("an incompatible change needs version %d.0, not %s", a+1, to.Version)
	case len(changes) > 0 && b == a && minorB == minorA:
		return fmt.Errorf("the contract changed and needs version %d.%d, not %s", a, minorA+1, to.Version)
	}
	return nil
}

func parse(v string) (major, minor int, err error) {
	x, y, ok := strings.Cut(v, ".")
	major, err1 := strconv.Atoi(x)
	minor, err2 := strconv.Atoi(y)
	if !ok || err1 != nil || err2 != nil || major < 1 || minor < 0 {
		return 0, 0, fmt.Errorf("version %q is not MAJOR.MINOR", v)
	}
	return major, minor, nil
}

// Read decodes a contract, and refuses what it does not know.
func Read(b []byte) (c Contract, err error) {
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return c, err
	}
	if len(c.Tools) == 0 {
		return c, errors.New("the contract has no tools")
	}
	_, _, err = parse(c.Version)
	return c, err
}

// Write encodes a contract with one field in each line.
func Write(c Contract) ([]byte, error) {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(c)
	return []byte(b.String()), err
}
