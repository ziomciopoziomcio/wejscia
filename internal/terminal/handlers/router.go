package handlers

import (
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"wejscia/internal/config"
	"wejscia/internal/models"
	"wejscia/internal/rules"
	"wejscia/internal/terminal/db"
	"wejscia/internal/terminal/scanner"
	termsync "wejscia/internal/terminal/sync"
	"wejscia/internal/terminal/web"
)

type TerminalServer struct {
	Cfg      *config.TerminalConfig
	Store    *db.Store
	Verifier *scanner.Verifier
	Worker   *termsync.Worker
	Hub      *termsync.SSEHub
	TmplPair *template.Template
	TmplScan *template.Template
}

func NewTerminalServer(
	cfg *config.TerminalConfig,
	store *db.Store,
	verifier *scanner.Verifier,
	worker *termsync.Worker,
	hub *termsync.SSEHub,
) (*TerminalServer, error) {
	tPair, err := template.ParseFS(web.AssetsFS, "templates/pairing.html")
	if err != nil {
		return nil, err
	}
	tScan, err := template.ParseFS(web.AssetsFS, "templates/scanner.html")
	if err != nil {
		return nil, err
	}
	return &TerminalServer{
		Cfg:      cfg,
		Store:    store,
		Verifier: verifier,
		Worker:   worker,
		Hub:      hub,
		TmplPair: tPair,
		TmplScan: tScan,
	}, nil
}

func (ts *TerminalServer) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)

	r.Get("/", ts.HandleIndex)
	r.Get("/static/jsQR.min.js", ts.HandleJsQR)

	r.Route("/api/local", func(r chi.Router) {
		r.Use(ts.corsPNAMiddleware)
		r.Options("/*", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})
		r.Get("/status", ts.HandleStatus)
		r.Get("/events", ts.HandleEvents)
		r.Post("/scan", ts.HandleScan)
		r.Get("/widget.js", ts.HandleWidgetJS)
	})

	return r
}

func (ts *TerminalServer) corsPNAMiddleware(next http.Handler) http.Handler {
	allowed := map[string]bool{
		"http://127.0.0.1:" + ts.Cfg.Port: true,
		"http://localhost:" + ts.Cfg.Port: true,
	}
	for _, o := range ts.Cfg.AllowedLocalOrigins {
		allowed[strings.TrimRight(o, "/")] = true
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := strings.TrimRight(r.Header.Get("Origin"), "/")
		if origin != "" && allowed[origin] {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.Header().Set("Access-Control-Allow-Private-Network", "true")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (ts *TerminalServer) HandleIndex(w http.ResponseWriter, r *http.Request) {
	st, err := ts.Store.GetOrCreateState()
	if err != nil {
		http.Error(w, "Błąd odczytu stanu terminala", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if st.APIToken == "" {
		_ = ts.TmplPair.Execute(w, map[string]any{
			"PairingCode": st.PairingCode,
			"ServerURL":   ts.Cfg.ServerURL,
		})
		return
	}
	name := st.TerminalName
	if name == "" {
		name = "Terminal Portierni"
	}
	_ = ts.TmplScan.Execute(w, map[string]any{
		"TerminalName":  name,
		"DirectionMode": st.DirectionMode,
	})
}

func (ts *TerminalServer) HandleStatus(w http.ResponseWriter, r *http.Request) {
	st, _ := ts.Store.GetOrCreateState()
	recent, _ := ts.Store.RecentScans(15)

	resp := models.LocalStatusResponse{
		Service:          "wejscia-terminal",
		Online:           ts.Worker.IsOnline(),
		PendingSyncCount: ts.Store.PendingSyncCount(),
		RecentScans:      recent,
	}
	if st != nil {
		resp.Paired = st.APIToken != ""
		resp.TerminalName = st.TerminalName
		resp.DirectionMode = st.DirectionMode
		resp.LastSyncAt = st.LastSyncAt
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(resp)
}

func (ts *TerminalServer) HandleScan(w http.ResponseWriter, r *http.Request) {
	var body struct {
		QRToken string `json:"qr_token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.QRToken) == "" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "Brak kodu QR"})
		return
	}

	now := rules.WarsawLocation()
	_ = now
	decision := ts.Verifier.VerifyAndRecord(body.QRToken, rulesNow())

	if !decision.Debounced {
		ts.Hub.Broadcast(termsync.SSEEvent{
			Type: "scan_result",
			Data: decision,
		})
		ts.Worker.TriggerLogFlush()
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(decision)
}

func (ts *TerminalServer) HandleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "SSE nieobsługiwane", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := ts.Hub.Subscribe()
	defer ts.Hub.Unsubscribe(ch)

	// Send initial comment to establish stream immediately
	_, _ = fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, open := <-ch:
			if !open {
				return
			}
			b, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
			flusher.Flush()
		}
	}
}

func (ts *TerminalServer) HandleWidgetJS(w http.ResponseWriter, r *http.Request) {
	data, err := web.AssetsFS.ReadFile("static/widget.js")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	_, _ = w.Write(data)
}

func (ts *TerminalServer) HandleJsQR(w http.ResponseWriter, r *http.Request) {
	data, err := web.AssetsFS.ReadFile("static/jsQR.min.js")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(data)
}
