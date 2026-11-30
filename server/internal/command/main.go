// Package command handles process arguments and signals for Flashlight binaries.
package command

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
)

func Main(run func(context.Context) error) {
	if len(os.Args) != 1 {
		log.Fatal("Flashlight accepts no command-line arguments. Configure it with FLASHLIGHT_* environment variables.")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx)
	stop()
	if err != nil {
		log.Fatal(err)
	}
}
