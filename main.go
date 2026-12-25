package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	cfg := loadConfig()
	store, err := openStore(cfg.DataDir)
	if err != nil {
		log.Fatalf("blackbox startup: %v", err)
	}
	defer store.close()

	collector := NewCollector(cfg, store)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go collector.Run(ctx)
	go watchExtras(ctx, store, collector.LocalHostID())
	go reportHost(ctx, store, collector.LocalHostID())

	handler := NewServer(cfg, store, collector)
	server := &http.Server{
		Addr:              cfg.Listen,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()
	log.Printf("blackbox listening on %s (data=%s)", cfg.Listen, cfg.DataDir)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("blackbox server: %v", err)
	}
}
