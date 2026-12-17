package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/deploydoubles/go-postgres/internal/config"
	"github.com/deploydoubles/go-postgres/internal/release"
	"github.com/deploydoubles/go-postgres/internal/server"
)

func main() {
	started := time.Now()
	root, err := os.Getwd()
	if err != nil {
		log.Fatal("application directory unavailable")
	}
	c := config.Load(root)
	commit := release.Resolve(root)
	if c.Token != "" && len(c.Token) < 32 {
		log.Print("DEPLOY_REPORT_TOKEN is shorter than 32 characters and is ignored")
	}
	if release.Failure(os.Getenv("DOUBLE_FAIL"), "boot", commit) {
		log.Print("Deliberate failure: DOUBLE_FAIL=boot")
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	srv := &http.Server{Addr: ":" + port, Handler: server.Handler(c, commit, started), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go func() {
		<-ctx.Done()
		shutdown, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_ = srv.Shutdown(shutdown)
	}()
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal("web process could not serve")
	}
}
