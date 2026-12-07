package main

import (
	"context"
	"log"
	"net/http"
	"time"

	"wejscia/internal/config"
	"wejscia/internal/server/auth"
	"wejscia/internal/server/db"
	"wejscia/internal/server/handlers"
	"wejscia/internal/server/media"
)

func main() {
	cfg := config.LoadServerConfig()

	store, err := db.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("Błąd otwarcia bazy danych: %v", err)
	}
	defer store.Close()

	renderer, err := handlers.NewRenderer()
	if err != nil {
		log.Fatalf("Błąd ładowania szablonów: %v", err)
	}

	pageHandler := &handlers.PageHandler{
		Store:    store,
		Renderer: renderer,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	authMgr, err := auth.NewManager(ctx, cfg, store, pageHandler.RenderForbidden)
	cancel()
	if err != nil {
		log.Fatalf("Błąd inicjalizacji OIDC: %v", err)
	}

	walletSvc := media.NewWalletService(cfg)
	mailer := media.NewMailer(cfg, walletSvc)

	termAPI := &handlers.TerminalAPI{Store: store}
	mediaHandler := &handlers.MediaHandler{
		Store:    store,
		Pages:    pageHandler,
		Renderer: renderer,
		Mailer:   mailer,
		Wallet:   walletSvc,
	}

	router := handlers.NewRouter(authMgr, pageHandler, termAPI, mediaHandler)

	addr := ":" + cfg.Port
	log.Printf("Uruchamianie wejscia-server na %s (DEV_BYPASS_AUTH=%v)", addr, cfg.DevBypassAuth)
	if err := http.ListenAndServe(addr, router); err != nil {
		log.Fatalf("Błąd serwera HTTP: %v", err)
	}
}
