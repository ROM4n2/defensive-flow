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
	if err := execute(os.Args[1:], os.Stdout); err != nil {
		var silent silentExitError
		if !errors.As(err, &silent) {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(1)
	}
}

func execute(args []string, out io.Writer) error {
	return executeWithService(args, out, app.NewService(nil))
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
		svc = app.NewService(nil)
	}
	if args[0] != "wb" {
		return errors.New(usage)
	}
	return runWorkbenchCLI(ctx, args[1:], out, svc)
}
