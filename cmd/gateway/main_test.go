package main

import (
	"context"
	"io"
	"strings"
	"testing"
)

func TestRunFailsFastOnInvalidConfig(t *testing.T) {
	env := map[string]string{"OCG_PAYMENTS_ENABLED": "true"}
	err := run(context.Background(), func(k string) string { return env[k] }, io.Discard, nil)
	if err == nil {
		t.Fatal("run succeeded with invalid configuration")
	}
	for _, want := range []string{"OCG_DATABASE_URL", "OCG_PAYMENTS_ENABLED"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s", err, want)
		}
	}
}
