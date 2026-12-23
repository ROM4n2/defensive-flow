package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func main() {
	os.Exit(runCLIWithService(os.Args[1:], os.Stdout, os.Stderr, app.NewService()))
}

func runCLIWithService(args []string, out, errOut io.Writer, svc *app.Service) int {
	if err := executeWithService(args, out, svc); err != nil {
		var silent silentExitError
		if !errors.As(err, &silent) {
			fmt.Fprintln(errOut, err)
		}
		return 1
	}
	return 0
}

func execute(args []string, out io.Writer) error {
	return executeWithService(args, out, app.NewService())
}

func executeWithService(args []string, out io.Writer, svc *app.Service) error {
	return executeWithContext(context.Background(), args, out, svc)
}

func executeWithContext(ctx context.Context, args []string, out io.Writer, svc *app.Service) error {
	const usage = "usage: dfs-flow " + wbUsage
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		_, err := fmt.Fprintln(out, usage)
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if svc == nil {
		svc = app.NewService()
	}
	if args[0] != "wb" {
		return errors.New(usage)
	}
	return runWorkbenchCLI(ctx, args[1:], out, svc)
}
