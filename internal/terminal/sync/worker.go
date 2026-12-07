package sync

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"wejscia/internal/config"
	"wejscia/internal/models"
	"wejscia/internal/terminal/db"
)

type SSEEvent struct {
	Type string `json:"type"` // "scan_result" or "sync_status"
	Data any    `json:"data"`
}

type SSEHub struct {
	mu      sync.RWMutex
	clients map[chan SSEEvent]struct{}
}

func NewSSEHub() *SSEHub {
	return &SSEHub{
		clients: make(map[chan SSEEvent]struct{}),
	}
}

func (h *SSEHub) Subscribe() chan SSEEvent {
	ch := make(chan SSEEvent, 32)
	h.mu.Lock()
	h.clients[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

func (h *SSEHub) Unsubscribe(ch chan SSEEvent) {
	h.mu.Lock()
	delete(h.clients, ch)
	close(ch)
	h.mu.Unlock()
}

func (h *SSEHub) Broadcast(ev SSEEvent) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch := range h.clients {
		select {
		case ch <- ev:
		default:
		}
	}
}

type Worker struct {
	cfg     *config.TerminalConfig
	store   *db.Store
	hub     *SSEHub
	client  *http.Client
	flushCh chan struct{}

	mu     sync.RWMutex
	online bool
}

func NewWorker(cfg *config.TerminalConfig, store *db.Store, hub *SSEHub) *Worker {
	return &Worker{
		cfg:     cfg,
		store:   store,
		hub:     hub,
		client:  &http.Client{Timeout: 8 * time.Second},
		flushCh: make(chan struct{}, 8),
	}
}

func (w *Worker) IsOnline() bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.online
}

func (w *Worker) setOnline(v bool) {
	w.mu.Lock()
	changed := w.online != v
	w.online = v
	w.mu.Unlock()
	if changed {
		w.broadcastStatus()
	}
}

func (w *Worker) broadcastStatus() {
	st, _ := w.store.GetOrCreateState()
	pending := w.store.PendingSyncCount()
	var lastSync *time.Time
	var paired bool
	var termName, dirMode string
	if st != nil {
		lastSync = st.LastSyncAt
		paired = st.APIToken != ""
		termName = st.TerminalName
		dirMode = st.DirectionMode
	}
	w.hub.Broadcast(SSEEvent{
		Type: "sync_status",
		Data: map[string]any{
			"paired":             paired,
			"terminal_name":      termName,
			"direction_mode":     dirMode,
			"online":             w.IsOnline(),
			"last_sync_at":       lastSync,
			"pending_sync_count": pending,
		},
	})
}

func (w *Worker) TriggerLogFlush() {
	select {
	case w.flushCh <- struct{}{}:
	default:
	}
}

func (w *Worker) Run(ctx context.Context) {
	interval := time.Duration(w.cfg.SyncIntervalSeconds) * time.Second
	if interval < 5*time.Second {
		interval = 20 * time.Second
	}

	// Initial attempt
	w.step(ctx)

	syncTicker := time.NewTicker(interval)
	pairTicker := time.NewTicker(3 * time.Second)
	defer syncTicker.Stop()
	defer pairTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-w.flushCh:
			st, _ := w.store.GetOrCreateState()
			if st != nil && st.APIToken != "" {
				w.pushLogs(ctx, st.APIToken)
			}
		case <-pairTicker.C:
			st, _ := w.store.GetOrCreateState()
			if st != nil && st.APIToken == "" {
				w.pollPairing(ctx, st.PairingCode)
			}
		case <-syncTicker.C:
			w.step(ctx)
		}
	}
}

func (w *Worker) step(ctx context.Context) {
	st, err := w.store.GetOrCreateState()
	if err != nil {
		return
	}
	if st.APIToken == "" {
		w.pollPairing(ctx, st.PairingCode)
		return
	}
	okPush := w.pushLogs(ctx, st.APIToken)
	okPull := w.pullSnapshot(ctx, st.APIToken)
	w.setOnline(okPush && okPull)
	w.broadcastStatus()
}

func (w *Worker) pollPairing(ctx context.Context, code string) {
	regBody, _ := json.Marshal(map[string]string{"pairing_code": code})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.cfg.ServerURL+"/api/terminal/pair/register", bytes.NewReader(regBody))
	if err == nil {
		req.Header.Set("Content-Type", "application/json")
		resp, err := w.client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
		}
	}

	pollReq, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/api/terminal/pair/poll?code=%s", w.cfg.ServerURL, code), nil)
	if err != nil {
		w.setOnline(false)
		return
	}
	resp, err := w.client.Do(pollReq)
	if err != nil {
		w.setOnline(false)
		return
	}
	defer resp.Body.Close()
	w.setOnline(true)

	var res struct {
		Paired           bool   `json:"paired"`
		APIToken         string `json:"api_token"`
		TerminalID       int64  `json:"terminal_id"`
		TerminalName     string `json:"terminal_name"`
		DefaultDirection string `json:"default_direction"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return
	}
	if res.Paired && res.APIToken != "" {
		if err := w.store.SavePairedState(res.APIToken, res.TerminalID, res.TerminalName, res.DefaultDirection); err == nil {
			_ = w.pullSnapshot(ctx, res.APIToken)
			w.broadcastStatus()
		}
	}
}

func (w *Worker) pushLogs(ctx context.Context, apiToken string) bool {
	for {
		events, err := w.store.GetUnsyncedEvents(100)
		if err != nil {
			return false
		}
		if len(events) == 0 {
			return true
		}

		pending := w.store.PendingSyncCount()
		payload, _ := json.Marshal(models.TerminalLogBatch{
			PendingCount: pending - len(events),
			Events:       events,
		})

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.cfg.ServerURL+"/api/terminal/logs", bytes.NewReader(payload))
		if err != nil {
			return false
		}
		req.Header.Set("Authorization", "Bearer "+apiToken)
		req.Header.Set("Content-Type", "application/json")

		resp, err := w.client.Do(req)
		if err != nil {
			w.setOnline(false)
			return false
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			w.setOnline(false)
			return false
		}

		uuids := make([]string, len(events))
		for i, ev := range events {
			uuids[i] = ev.EventUUID
		}
		if err := w.store.MarkEventsSynced(uuids); err != nil {
			return false
		}
		w.setOnline(true)
	}
}

func (w *Worker) pullSnapshot(ctx context.Context, apiToken string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, w.cfg.ServerURL+"/api/terminal/sync", nil)
	if err != nil {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+apiToken)
	resp, err := w.client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var snap models.SyncSnapshot
	if err := json.NewDecoder(resp.Body).Decode(&snap); err != nil {
		return false
	}
	if err := w.store.ReplaceSnapshot(&snap); err != nil {
		return false
	}
	return true
}
