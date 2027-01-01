package mcpserver

import (
	"bytes"
	"flag"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/mcpcontract"
)

var update = flag.Bool("update", false, "write the contract of the tools as they are now")

const contractFile = "../../api/mcp/gateway.json"

// The contract file says what the tools are. CI compares it with the one of the
// branch that a change goes into, and refuses what would break a client.
func TestToolsAreTheContract(t *testing.T) {
	old, err := os.ReadFile(contractFile)
	if err != nil {
		t.Fatal(err)
	}
	was, err := mcpcontract.Read(old)
	if err != nil {
		t.Fatal(err)
	}
	is, err := mcpcontract.Of(was.Version, toolsOf(t, whole(t)))
	if err != nil {
		t.Fatal(err)
	}
	now, err := mcpcontract.Write(is)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(old, now) {
		return
	}
	if *update {
		if err := os.WriteFile(contractFile, now, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range mcpcontract.Diff(was, is) {
		t.Log(c)
	}
	if !*update {
		t.Error("the tools are not what api/mcp/gateway.json says. If that is meant, read docs/MCP-CONTRACT.md, then run: go test ./internal/mcpserver -run TestToolsAreTheContract -update")
	}
}

// The document names every tool, with what the contract says of it.
func TestTheDocumentHasEveryTool(t *testing.T) {
	doc, err := os.ReadFile("../../docs/MCP-CONTRACT.md")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(contractFile)
	if err != nil {
		t.Fatal(err)
	}
	c, err := mcpcontract.Read(b)
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string][]string{}
	for line := range strings.Lines(string(doc)) {
		if cells := strings.Split(line, "|"); len(cells) == 7 && strings.HasPrefix(cells[1], " `") {
			for i := range cells {
				cells[i] = strings.TrimSpace(cells[i])
			}
			rows[strings.Trim(cells[1], "`")] = cells[2:5]
		}
	}
	say := map[bool]string{true: "Yes", false: "No"}
	for name, tool := range c.Tools {
		want := []string{"Reads", say[tool.OpenWorld], "No"}
		if !tool.ReadOnly {
			want[0] = "Changes watches"
		}
		for field := range tool.Input {
			if strings.Contains(field, "cep") {
				want[2] = "Yes"
			}
		}
		if !slices.Equal(rows[name], want) {
			t.Errorf("%s: the document says %q and the contract %q", name, rows[name], want)
		}
	}
	if len(rows) != len(c.Tools) || !strings.Contains(string(doc), "Contract version: **"+c.Version+"**") {
		t.Errorf("%d tools in the document, %d in the contract, version %s", len(rows), len(c.Tools), c.Version)
	}
}
