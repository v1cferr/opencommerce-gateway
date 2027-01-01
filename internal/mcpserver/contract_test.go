package mcpserver

import (
	"bytes"
	"flag"
	"os"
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
