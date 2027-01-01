package resolve

import "context"

// Sameness is whether a title names the product that somebody wants.
type Sameness string

// Unclear is an answer too: the title leaves out what would settle it.
const (
	Same      Sameness = "same"
	Different Sameness = "different"
	Unclear   Sameness = "unclear"
)

// Meaning compares titles with what is wanted by what they mean, where words
// are not enough. It answers each title, in order. Its answers are opinions:
// they never confirm a price, a stock or an identifier.
type Meaning interface {
	Compare(ctx context.Context, wanted string, titles []string) ([]Sameness, error)
}
