package main

import (
	"context"
	"log"
	"net/http"
	"os/signal"
	"syscall"

	"wejscia/internal/config"
	"wejscia/internal/terminal/db"
	"wejscia/internal/terminal/handlers"
	"wejscia/internal/terminal/scanner"
	termsync "wejscia/internal/terminal/sync"
)

func main() {
	cfg := config.LoadTerminalConfig()

	store, err := db.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("Błąd otwarcia lokalnej bazy danych: %v", err)
	}
	defer store.Close()

	st, err := store.GetOrCreateState()
	if err != nil {
		log.Fatalf("Błąd odczytu konfiguracji terminala: %v", err)
	}

	hub := termsync.NewSSEHub()
	worker := termsync.NewWorker(cfg, store, hub)
	verifier := scanner.NewVerifier(store)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go worker.Run(ctx)

	srv, err := handlers.NewTerminalServer(cfg, store, verifier, worker, hub)
	if err != nil {
		log.Fatalf("Błąd inicjalizacji interfejsu terminala: %v", err)
	}

	addr := cfg.Host + ":" + cfg.Port
	log.Printf("Uruchamianie wejscia-terminal na http://%s (serwer: %s, kod parowania: %s)", addr, cfg.ServerURL, st.PairingCode)

	httpServer := &http.Server{
		Addr:    addr,
		Handler: srv.Router(),
	}

	go func() {
		<-ctx.Done()
		_ = httpServer.Close()
	}()

	if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("Błąd serwera terminala: %v", err)
	}
}
