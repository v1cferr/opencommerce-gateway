// Package mcp embeds the contract of the MCP tools.
package mcp

import _ "embed"

// Gateway is the contract of the tools of the gateway, in the form of
// internal/mcpcontract.
//
//go:embed gateway.json
var Gateway []byte
