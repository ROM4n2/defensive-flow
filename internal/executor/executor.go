package executor

import (
	"fmt"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

func fmtExecErr(label string, res proc.Result, err error) error {
	if err != nil {
		return fmt.Errorf("%s: %w", label, err)
	}
	return fmt.Errorf("%s: exit %d (fault=%q)", label, res.ExitCode, res.Fault)
}
