// Package commercebench embeds the format of the benchmark's cases.
package commercebench

import _ "embed"

// CaseV1 is the JSON Schema of a case, version commercebench/v1.
//
//go:embed schema/v1/case.schema.json
var CaseV1 []byte

// PilotV1 is the JSON Schema of a set of requests that a person judges. It
// refers to CaseV1.
//
//go:embed schema/v1/pilot.schema.json
var PilotV1 []byte

// AgentV1 is the JSON Schema of a set of requests for a model with tools. It
// refers to CaseV1.
//
//go:embed schema/v1/agent.schema.json
var AgentV1 []byte
