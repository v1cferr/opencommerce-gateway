package inference

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Replay keeps answers and gives them again to the same question. Without
// Next it is offline: a new question is an error, never a call.
type Replay struct {
	Dir  string
	Next Completer
}

// Complete implements Completer.
func (c *Replay) Complete(ctx context.Context, r Request) (Response, error) {
	q, err := json.Marshal(r)
	if err != nil {
		return Response{}, fmt.Errorf("inference: %w", err)
	}
	h := sha256.Sum256(q)
	path := filepath.Join(c.Dir, hex.EncodeToString(h[:])+".json")
	b, err := os.ReadFile(path) //nolint:gosec // G304: the name is a hash.
	if err == nil {
		var res Response
		if err := json.Unmarshal(b, &res); err != nil {
			return res, fmt.Errorf("inference: kept answer: %w", err)
		}
		res.Replayed = true
		return res, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return Response{}, fmt.Errorf("inference: kept answer: %w", err)
	}
	if c.Next == nil {
		return Response{}, ErrNotRecorded
	}
	start := time.Now()
	res, err := c.Next.Complete(ctx, r)
	res.Millis = float64(time.Since(start).Microseconds()) / 1000
	if err == nil && r.Check != nil {
		err = r.Check(res.Output)
	}
	if err != nil {
		return res, err
	}
	// The question is not kept: it can have text of stores or of a person.
	b, err = json.Marshal(res)
	if err == nil {
		err = os.MkdirAll(c.Dir, 0o700)
	}
	if err == nil {
		err = os.WriteFile(path, b, 0o600)
	}
	if err != nil {
		return res, fmt.Errorf("inference: the answer was not kept: %w", err)
	}
	return res, nil
}
