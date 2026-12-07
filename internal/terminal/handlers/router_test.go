package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"wejscia/internal/config"
	"wejscia/internal/models"
	"wejscia/internal/terminal/db"
	"wejscia/internal/terminal/scanner"
	termsync "wejscia/internal/terminal/sync"
)

func TestLocalIntegrationAPIAndPNA(t *testing.T) {
	dir := t.TempDir()
	store, err := db.Open(filepath.Join(dir, "term.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer store.Close()

	cfg := &config.TerminalConfig{
		Host:                "127.0.0.1",
		Port:                "18095",
		AllowedLocalOrigins: []string{"https://portiernia.org"},
	}
	hub := termsync.NewSSEHub()
	worker := termsync.NewWorker(cfg, store, hub)
	verifier := scanner.NewVerifier(store)

	ts, err := NewTerminalServer(cfg, store, verifier, worker, hub)
	if err != nil {
		t.Fatalf("new terminal server: %v", err)
	}
	router := ts.Router()

	// 1. Preflight OPTIONS with PNA header
	reqOpt := httptest.NewRequest(http.MethodOptions, "/api/local/status", nil)
	reqOpt.Header.Set("Origin", "https://portiernia.org")
	reqOpt.Header.Set("Access-Control-Request-Private-Network", "true")
	recOpt := httptest.NewRecorder()
	router.ServeHTTP(recOpt, reqOpt)
	if recOpt.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d", recOpt.Code)
	}
	if recOpt.Header().Get("Access-Control-Allow-Origin") != "https://portiernia.org" {
		t.Fatalf("missing CORS allow origin header")
	}
	if recOpt.Header().Get("Access-Control-Allow-Private-Network") != "true" {
		t.Fatalf("missing PNA header")
	}

	// 2. GET /api/local/status
	reqSt := httptest.NewRequest(http.MethodGet, "/api/local/status", nil)
	recSt := httptest.NewRecorder()
	router.ServeHTTP(recSt, reqSt)
	if recSt.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recSt.Code)
	}
	var statusResp models.LocalStatusResponse
	if err := json.NewDecoder(recSt.Body).Decode(&statusResp); err != nil || statusResp.Service != "wejscia-terminal" {
		t.Fatalf("unexpected status response: %+v (err=%v)", statusResp, err)
	}

	// 3. POST /api/local/scan
	reqScan := httptest.NewRequest(http.MethodPost, "/api/local/scan", bytes.NewBufferString(`{"qr_token":"unknown-123"}`))
	reqScan.Header.Set("Content-Type", "application/json")
	recScan := httptest.NewRecorder()
	router.ServeHTTP(recScan, reqScan)
	if recScan.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recScan.Code)
	}
	var dec models.ScanDecision
	if err := json.NewDecoder(recScan.Body).Decode(&dec); err != nil || dec.Status != models.StatusDenied {
		t.Fatalf("expected DENIED decision, got %+v", dec)
	}

	// 4. GET /api/local/widget.js
	reqW := httptest.NewRequest(http.MethodGet, "/api/local/widget.js", nil)
	recW := httptest.NewRecorder()
	router.ServeHTTP(recW, reqW)
	if recW.Code != http.StatusOK || recW.Body.Len() < 100 {
		t.Fatalf("expected widget.js 200, got %d", recW.Code)
	}
}
