package commerce

import (
	"errors"
	"fmt"
	"net/url"
	"time"
)

// Status says how far an observed value can be trusted. The gateway never
// turns "unknown" into false or zero: absent information stays absent.
type Status string

const (
	// Verified: confirmed by an authoritative source (official API or feed,
	// or a live check of the merchant page) at RetrievedAt.
	StatusVerified Status = "verified"
	// Corroborated: the same value seen in at least two independent sources.
	StatusCorroborated Status = "corroborated"
	// Inferred: derived (heuristics or LLM extraction), not observed directly.
	StatusInferred Status = "inferred"
	// Stale: was observed, but is older than the freshness policy allows.
	StatusStale Status = "stale"
	// Conflicting: sources disagree; Candidates holds each version.
	StatusConflicting Status = "conflicting"
	// Unknown: no trustworthy observation exists.
	StatusUnknown Status = "unknown"
)

func (s Status) valid() bool {
	switch s {
	case StatusVerified, StatusCorroborated, StatusInferred, StatusStale, StatusConflicting, StatusUnknown:
		return true
	}
	return false
}

// Method is how a piece of evidence was obtained, from most to least
// preferred.
type Method string

const (
	MethodOfficialAPI   Method = "official_api"
	MethodMerchantFeed  Method = "merchant_feed"
	MethodJSONLD        Method = "json_ld"
	MethodDeterministic Method = "deterministic_extraction"
	MethodBrowser       Method = "browser_render"
	MethodLLM           Method = "llm_extraction"
	MethodManual        Method = "manual"
)

func (m Method) valid() bool {
	switch m {
	case MethodOfficialAPI, MethodMerchantFeed, MethodJSONLD, MethodDeterministic, MethodBrowser, MethodLLM, MethodManual:
		return true
	}
	return false
}

// Evidence records one retrieval that supports one or more field values.
type Evidence struct {
	ID          string    `json:"id"`
	ProviderID  string    `json:"provider_id"`
	SourceURL   string    `json:"source_url"`
	RetrievedAt time.Time `json:"retrieved_at"`
	Method      Method    `json:"method"`
}

func (e Evidence) validate() error {
	var errs []error
	if e.ID == "" || e.ProviderID == "" {
		errs = append(errs, errors.New("id and provider_id are required"))
	}
	if u, err := url.Parse(e.SourceURL); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		errs = append(errs, fmt.Errorf("source_url %q is not an absolute http(s) URL", e.SourceURL))
	}
	if e.RetrievedAt.IsZero() {
		errs = append(errs, errors.New("retrieved_at is required"))
	}
	if !e.Method.valid() {
		errs = append(errs, fmt.Errorf("method %q is not supported", e.Method))
	}
	return errors.Join(errs...)
}

// Candidate is one source's version of a conflicting value.
type Candidate[T any] struct {
	Value    T        `json:"value"`
	Evidence []string `json:"evidence"`
}

// Field is an observed value with its provenance. Evidence holds IDs of
// Evidence records attached to the enclosing aggregate (an Offer).
type Field[T any] struct {
	Status     Status         `json:"status"`
	Value      *T             `json:"value,omitempty"`
	Evidence   []string       `json:"evidence,omitempty"`
	Candidates []Candidate[T] `json:"candidates,omitempty"`
}

// Known builds a field with a value, a status and its evidence IDs.
func Known[T any](status Status, v T, evidence ...string) Field[T] {
	return Field[T]{Status: status, Value: &v, Evidence: evidence}
}

// Unknown builds an explicitly unknown field.
func Unknown[T any]() Field[T] { return Field[T]{Status: StatusUnknown} }

// evidenceIndex resolves evidence IDs inside one aggregate.
type evidenceIndex map[string]Evidence

// validateField checks the shape rules every status imposes, that every
// referenced evidence exists, and, through check, the value itself.
func validateField[T any](name string, f Field[T], idx evidenceIndex, check func(T) error) error {
	var errs []error
	refs := func(ids []string) {
		for _, id := range ids {
			if _, ok := idx[id]; !ok {
				errs = append(errs, fmt.Errorf("evidence %q is not attached", id))
			}
		}
	}
	switch {
	case !f.Status.valid():
		errs = append(errs, fmt.Errorf("status %q is not supported", f.Status))
	case f.Status == StatusUnknown:
		if f.Value != nil || len(f.Candidates) > 0 {
			errs = append(errs, errors.New("unknown must not carry a value or candidates"))
		}
	case f.Status == StatusConflicting:
		if f.Value != nil {
			errs = append(errs, errors.New("conflicting carries candidates, not a value"))
		}
		if len(f.Candidates) < 2 {
			errs = append(errs, errors.New("conflicting needs at least two candidates"))
		}
		for _, c := range f.Candidates {
			if len(c.Evidence) == 0 {
				errs = append(errs, errors.New("every candidate needs evidence"))
			}
			refs(c.Evidence)
			if check != nil {
				if err := check(c.Value); err != nil {
					errs = append(errs, err)
				}
			}
		}
	default:
		if f.Value == nil {
			errs = append(errs, fmt.Errorf("%s needs a value", f.Status))
		} else if check != nil {
			if err := check(*f.Value); err != nil {
				errs = append(errs, err)
			}
		}
		if len(f.Candidates) > 0 {
			errs = append(errs, fmt.Errorf("%s must not carry candidates", f.Status))
		}
		if len(f.Evidence) == 0 {
			errs = append(errs, fmt.Errorf("%s needs evidence", f.Status))
		}
		refs(f.Evidence)
		if f.Status == StatusCorroborated && distinctSources(f.Evidence, idx) < 2 {
			errs = append(errs, errors.New("corroborated needs evidence from at least two providers"))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

func distinctSources(ids []string, idx evidenceIndex) int {
	seen := map[string]bool{}
	for _, id := range ids {
		if e, ok := idx[id]; ok {
			seen[e.ProviderID] = true
		}
	}
	return len(seen)
}
