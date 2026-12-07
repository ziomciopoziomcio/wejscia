package db

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"

	"wejscia/internal/models"
	"wejscia/internal/rules"
)

type Store struct {
	DB *sql.DB
}

type TerminalState struct {
	PairingCode   string
	APIToken      string
	TerminalID    int64
	TerminalName  string
	DirectionMode string
	LastSyncAt    *time.Time
}

func Open(dbPath string) (*Store, error) {
	if dir := filepath.Dir(dbPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
	}

	sqlDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(1)

	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA busy_timeout=5000;",
	} {
		if _, err := sqlDB.Exec(pragma); err != nil {
			_ = sqlDB.Close()
			return nil, err
		}
	}

	s := &Store{DB: sqlDB}
	if err := s.migrate(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.DB.Close()
}

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS terminal_config (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS cached_tokens (
	qr_token TEXT PRIMARY KEY,
	person_type TEXT NOT NULL,
	person_id INTEGER NOT NULL,
	person_name TEXT NOT NULL,
	relation TEXT NOT NULL DEFAULT '',
	class_id INTEGER NOT NULL DEFAULT 0,
	class_name TEXT NOT NULL DEFAULT '',
	active INTEGER NOT NULL DEFAULT 1,
	valid_from DATETIME,
	valid_until DATETIME,
	last_direction_today TEXT NOT NULL DEFAULT '',
	rules_json TEXT NOT NULL DEFAULT '[]'
);

CREATE TABLE IF NOT EXISTS local_events (
	event_uuid TEXT PRIMARY KEY,
	person_type TEXT NOT NULL,
	person_id INTEGER NOT NULL,
	person_name TEXT NOT NULL,
	class_name TEXT NOT NULL DEFAULT '',
	direction TEXT NOT NULL,
	status TEXT NOT NULL,
	deny_reason TEXT NOT NULL DEFAULT '',
	scanned_at DATETIME NOT NULL,
	synced INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_local_events_synced ON local_events(synced, scanned_at);
CREATE INDEX IF NOT EXISTS idx_local_events_person ON local_events(person_type, person_id, scanned_at);
`
	_, err := s.DB.Exec(schema)
	if err != nil {
		return err
	}
	// Migration-safe column addition for existing terminal.db files
	_, _ = s.DB.Exec(`ALTER TABLE cached_tokens ADD COLUMN last_direction_today TEXT NOT NULL DEFAULT ''`)
	return nil
}

func (s *Store) getCfg(key string) string {
	var v string
	_ = s.DB.QueryRow(`SELECT value FROM terminal_config WHERE key = ?`, key).Scan(&v)
	return v
}

func (s *Store) setCfg(key, val string) error {
	_, err := s.DB.Exec(`INSERT INTO terminal_config (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, val)
	return err
}

func (s *Store) GetOrCreateState() (*TerminalState, error) {
	code := s.getCfg("pairing_code")
	if code == "" {
		code = generatePairingCode()
		if err := s.setCfg("pairing_code", code); err != nil {
			return nil, err
		}
	}
	dir := s.getCfg("direction_mode")
	if dir == "" {
		dir = models.DirectionAuto
	}
	var lastSync *time.Time
	if ls := s.getCfg("last_sync_at"); ls != "" {
		if t, err := time.Parse(time.RFC3339, ls); err == nil {
			lastSync = &t
		}
	}
	var termID int64
	if idStr := s.getCfg("terminal_id"); idStr != "" {
		_, _ = fmt.Sscan(idStr, &termID)
	}
	return &TerminalState{
		PairingCode:   code,
		APIToken:      s.getCfg("api_token"),
		TerminalID:    termID,
		TerminalName:  s.getCfg("terminal_name"),
		DirectionMode: dir,
		LastSyncAt:    lastSync,
	}, nil
}

func (s *Store) SavePairedState(apiToken string, terminalID int64, name, direction string) error {
	if direction == "" {
		direction = models.DirectionAuto
	}
	for k, v := range map[string]string{
		"api_token":      apiToken,
		"terminal_id":    fmt.Sprintf("%d", terminalID),
		"terminal_name":  name,
		"direction_mode": direction,
	} {
		if err := s.setCfg(k, v); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) ReplaceSnapshot(snap *models.SyncSnapshot) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM cached_tokens`); err != nil {
		return err
	}

	stmt, err := tx.Prepare(`
		INSERT INTO cached_tokens (qr_token, person_type, person_id, person_name, relation, class_id, class_name, active, valid_from, valid_until, last_direction_today, rules_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, t := range snap.Tokens {
		rulesBytes, _ := json.Marshal(t.Rules)
		active := 0
		if t.Active {
			active = 1
		}
		if _, err := stmt.Exec(t.QRToken, t.PersonType, t.PersonID, t.PersonName, t.Relation, t.ClassID, t.ClassName, active, t.ValidFrom, t.ValidUntil, t.LastDirectionToday, string(rulesBytes)); err != nil {
			return err
		}
	}

	if snap.TerminalName != "" {
		_, _ = tx.Exec(`INSERT INTO terminal_config (key, value) VALUES ('terminal_name', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, snap.TerminalName)
	}
	if snap.DefaultDirection != "" {
		_, _ = tx.Exec(`INSERT INTO terminal_config (key, value) VALUES ('direction_mode', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, snap.DefaultDirection)
	}
	nowStr := time.Now().In(rules.WarsawLocation()).Format(time.RFC3339)
	_, _ = tx.Exec(`INSERT INTO terminal_config (key, value) VALUES ('last_sync_at', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, nowStr)

	return tx.Commit()
}

func (s *Store) LookupToken(qrToken string) (*models.SyncTokenRecord, error) {
	var rec models.SyncTokenRecord
	var active int
	var rulesJSON string
	var vf, vu sql.NullTime
	err := s.DB.QueryRow(`
		SELECT qr_token, person_type, person_id, person_name, relation, class_id, class_name, active, valid_from, valid_until, last_direction_today, rules_json
		FROM cached_tokens WHERE qr_token = ?`, qrToken).
		Scan(&rec.QRToken, &rec.PersonType, &rec.PersonID, &rec.PersonName, &rec.Relation, &rec.ClassID, &rec.ClassName, &active, &vf, &vu, &rec.LastDirectionToday, &rulesJSON)
	if err != nil {
		return nil, err
	}
	rec.Active = active == 1
	if vf.Valid {
		t := vf.Time
		rec.ValidFrom = &t
	}
	if vu.Valid {
		t := vu.Time
		rec.ValidUntil = &t
	}
	rec.Rules = rules.ParseTimeWindowsJSON(rulesJSON)
	return &rec, nil
}

func (s *Store) LastAllowedDirectionToday(personType string, personID int64, todayDate string) string {
	var dir string
	err := s.DB.QueryRow(`
		SELECT direction FROM local_events
		WHERE person_type = ? AND person_id = ? AND status = 'ALLOWED' AND substr(scanned_at, 1, 10) = ?
		ORDER BY scanned_at DESC LIMIT 1`,
		personType, personID, todayDate,
	).Scan(&dir)
	if err != nil {
		return ""
	}
	return dir
}

func (s *Store) InsertLocalEvent(ev models.AccessLog) error {
	scannedStr := ev.ScannedAt.In(rules.WarsawLocation()).Format(time.RFC3339)
	_, err := s.DB.Exec(`
		INSERT OR IGNORE INTO local_events (event_uuid, person_type, person_id, person_name, class_name, direction, status, deny_reason, scanned_at, synced)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0)`,
		ev.EventUUID, ev.PersonType, ev.PersonID, ev.PersonName, ev.ClassName, ev.Direction, ev.Status, ev.DenyReason, scannedStr,
	)
	return err
}

func (s *Store) PendingSyncCount() int {
	var c int
	_ = s.DB.QueryRow(`SELECT COUNT(*) FROM local_events WHERE synced = 0`).Scan(&c)
	return c
}

func (s *Store) GetUnsyncedEvents(limit int) ([]models.AccessLog, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.DB.Query(`
		SELECT event_uuid, person_type, person_id, person_name, class_name, direction, status, deny_reason, scanned_at
		FROM local_events WHERE synced = 0
		ORDER BY scanned_at ASC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.AccessLog
	for rows.Next() {
		var ev models.AccessLog
		if err := rows.Scan(&ev.EventUUID, &ev.PersonType, &ev.PersonID, &ev.PersonName, &ev.ClassName, &ev.Direction, &ev.Status, &ev.DenyReason, &ev.ScannedAt); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (s *Store) MarkEventsSynced(uuids []string) error {
	if len(uuids) == 0 {
		return nil
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.Prepare(`UPDATE local_events SET synced = 1 WHERE event_uuid = ?`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, id := range uuids {
		if _, err := stmt.Exec(id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) RecentScans(limit int) ([]models.ScanDecision, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.DB.Query(`
		SELECT event_uuid, person_type, person_name, class_name, direction, status, deny_reason, scanned_at
		FROM local_events ORDER BY scanned_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.ScanDecision
	for rows.Next() {
		var d models.ScanDecision
		if err := rows.Scan(&d.EventUUID, &d.PersonType, &d.PersonName, &d.ClassName, &d.Direction, &d.Status, &d.DenyReason, &d.ScannedAt); err != nil {
			return nil, err
		}
		d.RoleLabel = roleLabelPL(d.PersonType, "")
		if d.Status == models.StatusAllowed {
			if d.Direction == models.DirectionOut {
				d.Message = "WYJŚCIE OK"
			} else {
				d.Message = "WEJŚCIE OK"
			}
		} else {
			d.Message = "BRAK DOSTĘPU"
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func roleLabelPL(pType, relation string) string {
	switch pType {
	case models.PersonTypeStudent:
		return "Uczeń"
	case models.PersonTypeParent:
		if relation != "" {
			return "Rodzic (" + relation + ")"
		}
		return "Rodzic"
	case models.PersonTypeGuest:
		return "Gość"
	default:
		return "Nieznany"
	}
}

func generatePairingCode() string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	out := make([]byte, 6)
	for i := range b {
		out[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(out)
}
