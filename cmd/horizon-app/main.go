// Command horizon-app connects to a remote Horizon deployment without a source checkout.
package main

import (
	"context"
	"horizon/internal/appcli"
	"os"
	"os/signal"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	code := appcli.Run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	cancel()
	os.Exit(code)
}
