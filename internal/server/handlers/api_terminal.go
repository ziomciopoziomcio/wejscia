package handlers

import (
	"encoding/json"
	"net/http"
	"strings"

	"wejscia/internal/models"
	"wejscia/internal/server/db"
)

type TerminalAPI struct {
	Store *db.Store
}

func (api *TerminalAPI) HandlePairRegister(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PairingCode string `json:"pairing_code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(strings.TrimSpace(body.PairingCode)) < 4 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Nieprawidłowy kod parowania"})
		return
	}
	code := strings.ToUpper(strings.TrimSpace(body.PairingCode))
	t, err := api.Store.RegisterOrGetPendingTerminal(code)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Błąd rejestracji terminala"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"paired":            t.APIToken != "",
		"pairing_code":      t.PairingCode,
		"terminal_name":     t.Name,
		"default_direction": t.DefaultDirection,
	})
}

func (api *TerminalAPI) HandlePairPoll(w http.ResponseWriter, r *http.Request) {
	code := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("code")))
	if code == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Brak kodu parowania"})
		return
	}
	t, err := api.Store.RegisterOrGetPendingTerminal(code)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Błąd odczytu terminala"})
		return
	}
	if t.APIToken == "" {
		writeJSON(w, http.StatusOK, map[string]any{"paired": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"paired":            true,
		"api_token":         t.APIToken,
		"terminal_id":       t.ID,
		"terminal_name":     t.Name,
		"default_direction": t.DefaultDirection,
	})
}

func (api *TerminalAPI) authenticateTerminal(r *http.Request) (*models.Terminal, bool) {
	authHeader := r.Header.Get("Authorization")
	if !strings.HasPrefix(authHeader, "Bearer ") {
		return nil, false
	}
	token := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
	if token == "" {
		return nil, false
	}
	t, err := api.Store.GetTerminalByToken(token)
	if err != nil {
		return nil, false
	}
	return t, true
}

func (api *TerminalAPI) HandleSync(w http.ResponseWriter, r *http.Request) {
	t, ok := api.authenticateTerminal(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Nieautoryzowany terminal"})
		return
	}
	snap, err := api.Store.BuildSyncSnapshot(t)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Błąd budowania migawki synchronizacji"})
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (api *TerminalAPI) HandleLogs(w http.ResponseWriter, r *http.Request) {
	t, ok := api.authenticateTerminal(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Nieautoryzowany terminal"})
		return
	}
	var batch models.TerminalLogBatch
	if err := json.NewDecoder(r.Body).Decode(&batch); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Nieprawidłowy format paczki zdarzeń"})
		return
	}
	inserted, err := api.Store.InsertAccessLogBatch(t.ID, batch)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Błąd zapisu zdarzeń"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":   "ok",
		"received": len(batch.Events),
		"inserted": inserted,
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
