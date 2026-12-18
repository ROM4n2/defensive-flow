package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestLegacyCommandsRejectedWithUsage(t *testing.T) {
	for _, cmd := range []string{"demo", "trial", "status"} {
		var out bytes.Buffer
		err := execute([]string{cmd}, &out)
		if err == nil || !strings.Contains(err.Error(), "usage: dfs-flow wb ") {
			t.Fatalf("expected usage error for legacy command %q, got %v", cmd, err)
		}
	}
}
