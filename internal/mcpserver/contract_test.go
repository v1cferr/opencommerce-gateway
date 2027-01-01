package mcpserver

import (
	"bytes"
	"flag"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/v1cferr/opencommerce-gateway/internal/mcpcontract"
)

var update = flag.Bool("update", false, "write the contract of the tools as they are now")

const contractDir = "../../api/mcp/"

// profiles are the contracts, and the server of each with all its tools.
func profiles(t *testing.T) map[string]*mcp.Server {
	svc := whole(t)
	return map[string]*mcp.Server{
		"gateway.json": New(svc, "test"),
		"remote.json":  NewRemote(RemoteService(svc), "test", func(string) bool { return true }),
	}
}

func contract(t *testing.T, file string) ([]byte, mcpcontract.Contract) {
	t.Helper()
	b, err := os.ReadFile(contractDir + file)
	if err != nil {
		t.Fatal(err)
	}
	c, err := mcpcontract.Read(b)
	if err != nil {
		t.Fatal(err)
	}
	return b, c
}

// The contract files say what the tools are. CI compares them with those of the
// branch that a change goes into, and refuses what would break a client.
func TestToolsAreTheContract(t *testing.T) {
	for file, server := range profiles(t) {
		t.Run(file, func(t *testing.T) {
			old, was := contract(t, file)
			list, err := connect(t, server).ListTools(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}
			is, err := mcpcontract.Of(was.Version, list.Tools)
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
				if err := os.WriteFile(contractDir+file, now, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			for _, c := range mcpcontract.Diff(was, is) {
				t.Log(c)
			}
			if !*update {
				t.Errorf("the tools are not what api/mcp/%s says. If that is meant, read docs/MCP-CONTRACT.md, then run: go test ./internal/mcpserver -run TestToolsAreTheContract -update", file)
			}
		})
	}
}

// What a remote client is given only reads, and has no place for a CEP.
func TestTheRemoteContractOnlyReads(t *testing.T) {
	_, c := contract(t, "remote.json")
	_, main := contract(t, "gateway.json")
	for name, tool := range c.Tools {
		if _, ok := main.Tools[name]; !ok || !tool.ReadOnly || tool.Destructive {
			t.Errorf("%s: %+v", name, tool)
		}
		for field := range tool.Input {
			if strings.Contains(field, "cep") {
				t.Errorf("%s takes %s", name, field)
			}
		}
	}
}

// The document names every tool, with what the contract says of it.
func TestTheDocumentHasEveryTool(t *testing.T) {
	doc, err := os.ReadFile("../../docs/MCP-CONTRACT.md")
	if err != nil {
		t.Fatal(err)
	}
	_, c := contract(t, "gateway.json")
	rows := map[string][]string{}
	_, tools, _ := strings.Cut(string(doc), "\n## Tools\n")
	tools, _, _ = strings.Cut(tools, "\n## ")
	for line := range strings.Lines(tools) {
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
