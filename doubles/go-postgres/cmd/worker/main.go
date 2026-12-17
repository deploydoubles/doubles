package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/deploydoubles/go-postgres/internal/config"
	"github.com/deploydoubles/go-postgres/internal/release"
	"github.com/deploydoubles/go-postgres/internal/report"
)

func main() {
	if len(os.Args) > 2 || len(os.Args) == 2 && os.Args[1] != "once" {
		log.Fatal("usage: worker [once]")
	}
	root, err := os.Getwd()
	if err != nil {
		log.Fatal("application directory unavailable")
	}
	runner := report.Runner{Config: config.Load(root), Commit: release.Resolve(root)}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if len(os.Args) == 2 {
		// A cron run is not a new long-lived process taking over the schedule.
		if runner.Once(ctx, time.Now().Unix(), false) != nil {
			log.Fatal("scheduled run could not store results")
		}
		return
	}
	runner.Loop(ctx, func(error) { log.Print("scheduled run could not store results") })
}
