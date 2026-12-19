//go:build !windows

package main

import (
	"bytes"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func TestWorkbenchCLIUsageOnNonWindows(t *testing.T) {
	var out bytes.Buffer
	if err := executeWithService([]string{"wb", "--help"}, &out, app.NewService()); err != nil {
		t.Fatal(err)
	}
}
