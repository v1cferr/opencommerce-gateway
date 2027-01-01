// Package commercebench embeds the format of the benchmark's cases.
package commercebench

import _ "embed"

// CaseV1 is the JSON Schema of a case, version commercebench/v1.
//
//go:embed schema/v1/case.schema.json
var CaseV1 []byte
