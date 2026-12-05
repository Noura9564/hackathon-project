package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"ghostwallet/backend/internal/config"
	"ghostwallet/backend/internal/httpapi"
	"ghostwallet/backend/internal/llm"
	"ghostwallet/backend/internal/store"
)

func main() {
	cfg := config.Load()
	db, err := store.Open(cfg.DatabasePath)
	if err != nil {
		log.Fatalf("database initialization failed: %v", err)
	}
	defer db.Close()

	ai := llm.New(cfg.LLMServiceURL)
	api := httpapi.New(cfg, db, ai)
	server := &http.Server{
		Addr:              net.JoinHostPort(cfg.Host, cfg.Port),
		Handler:           api.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		log.Printf("GhostWalllet API listening on http://%s", net.JoinHostPort(cfg.Host, cfg.Port))
		log.Printf("SQLite database: %s", cfg.DatabasePath)
		log.Printf("Python LLM service: %s", cfg.LLMServiceURL)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("HTTP server failed: %v", err)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("graceful shutdown failed: %v", err)
	}
}
