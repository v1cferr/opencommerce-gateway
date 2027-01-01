package inference

import (
	"context"
	"encoding/json"
	"fmt"
)

// Estimate takes the place of a model to tell what a Meaning would ask,
// without asking: it answers "unclear" to everything.
type Estimate struct {
	Calls int
	// MostMicroUSD is what would be reserved for all calls. They cost less.
	MostMicroUSD int64
}

// Complete implements Completer.
func (e *Estimate) Complete(_ context.Context, r Request) (Response, error) {
	cost, err := most(r)
	if err != nil {
		return Response{}, err
	}
	var in struct {
		Titles []titleIn `json:"titles"`
	}
	if err := json.Unmarshal([]byte(r.Input), &in); err != nil {
		return Response{}, fmt.Errorf("inference: %w", err)
	}
	e.Calls++
	e.MostMicroUSD += cost
	type said struct {
		N      int    `json:"n"`
		Answer string `json:"answer"`
	}
	out := struct {
		Answers []said `json:"answers"`
	}{[]said{}}
	for _, t := range in.Titles {
		out.Answers = append(out.Answers, said{t.N, "unclear"})
	}
	b, err := json.Marshal(out)
	return Response{Model: "none", Output: b}, err
}
