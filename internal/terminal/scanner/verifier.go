package scanner

import (
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"wejscia/internal/models"
	"wejscia/internal/rules"
	"wejscia/internal/terminal/db"
)

type Verifier struct {
	Store *db.Store

	mu       sync.Mutex
	lastScan map[string]time.Time
}

func NewVerifier(store *db.Store) *Verifier {
	return &Verifier{
		Store:    store,
		lastScan: make(map[string]time.Time),
	}
}

// VerifyAndRecord validates a QR token locally against terminal.db and persists the scan event.
func (v *Verifier) VerifyAndRecord(qrToken string, now time.Time) models.ScanDecision {
	qrToken = strings.TrimSpace(qrToken)
	localNow := now.In(rules.WarsawLocation())

	// 10-second anti-bounce protection
	v.mu.Lock()
	if prev, ok := v.lastScan[qrToken]; ok && localNow.Sub(prev) < 10*time.Second {
		v.mu.Unlock()
		return models.ScanDecision{
			QRToken:   qrToken,
			Debounced: true,
			ScannedAt: localNow,
		}
	}
	v.lastScan[qrToken] = localNow
	v.mu.Unlock()

	state, _ := v.Store.GetOrCreateState()
	dirMode := models.DirectionAuto
	if state != nil && state.DirectionMode != "" {
		dirMode = state.DirectionMode
	}

	evUUID := uuid.NewString()
	rec, err := v.Store.LookupToken(qrToken)
	if err != nil {
		decision := models.ScanDecision{
			EventUUID:  evUUID,
			QRToken:    qrToken,
			Status:     models.StatusDenied,
			Direction:  resolveFallbackDirection(dirMode),
			PersonType: "UNKNOWN",
			PersonName: "Nieznany kod",
			RoleLabel:  "Nieznany",
			Message:    "BRAK DOSTĘPU",
			DenyReason: "Nieznany kod QR",
			ScannedAt:  localNow,
		}
		v.persistDecision(0, decision)
		return decision
	}

	// Determine direction
	dir := dirMode
	if dir == models.DirectionAuto || dir == "" {
		today := localNow.Format("2006-01-02")
		lastDir := v.Store.LastAllowedDirectionToday(rec.PersonType, rec.PersonID, today)
		if lastDir == "" {
			lastDir = rec.LastDirectionToday
		}
		if lastDir == models.DirectionIn {
			dir = models.DirectionOut
		} else {
			dir = models.DirectionIn
		}
	}

	roleLabel := formatRoleLabel(rec.PersonType, rec.Relation)

	// Check active status
	if !rec.Active {
		decision := models.ScanDecision{
			EventUUID:  evUUID,
			QRToken:    qrToken,
			Status:     models.StatusDenied,
			Direction:  dir,
			PersonType: rec.PersonType,
			PersonName: rec.PersonName,
			ClassName:  rec.ClassName,
			RoleLabel:  roleLabel,
			Message:    "BRAK DOSTĘPU",
			DenyReason: "Kod nieaktywny",
			ScannedAt:  localNow,
		}
		v.persistDecision(rec.PersonID, decision)
		return decision
	}

	// Check guest pass validity dates
	if rec.ValidFrom != nil && localNow.Before(*rec.ValidFrom) {
		decision := models.ScanDecision{
			EventUUID:  evUUID,
			QRToken:    qrToken,
			Status:     models.StatusDenied,
			Direction:  dir,
			PersonType: rec.PersonType,
			PersonName: rec.PersonName,
			ClassName:  rec.ClassName,
			RoleLabel:  roleLabel,
			Message:    "BRAK DOSTĘPU",
			DenyReason: "Przepustka jeszcze nie obowiązuje",
			ScannedAt:  localNow,
		}
		v.persistDecision(rec.PersonID, decision)
		return decision
	}
	if rec.ValidUntil != nil && localNow.After(*rec.ValidUntil) {
		decision := models.ScanDecision{
			EventUUID:  evUUID,
			QRToken:    qrToken,
			Status:     models.StatusDenied,
			Direction:  dir,
			PersonType: rec.PersonType,
			PersonName: rec.PersonName,
			ClassName:  rec.ClassName,
			RoleLabel:  roleLabel,
			Message:    "BRAK DOSTĘPU",
			DenyReason: "Przepustka wygasła",
			ScannedAt:  localNow,
		}
		v.persistDecision(rec.PersonID, decision)
		return decision
	}

	// Evaluate time-window rules
	allowed, denyReason := rules.Evaluate(rec.Rules, localNow, dir)
	if !allowed {
		decision := models.ScanDecision{
			EventUUID:  evUUID,
			QRToken:    qrToken,
			Status:     models.StatusDenied,
			Direction:  dir,
			PersonType: rec.PersonType,
			PersonName: rec.PersonName,
			ClassName:  rec.ClassName,
			RoleLabel:  roleLabel,
			Message:    "BRAK DOSTĘPU",
			DenyReason: denyReason,
			ScannedAt:  localNow,
		}
		v.persistDecision(rec.PersonID, decision)
		return decision
	}

	msg := "WEJŚCIE OK"
	if dir == models.DirectionOut {
		msg = "WYJŚCIE OK"
	}

	decision := models.ScanDecision{
		EventUUID:  evUUID,
		QRToken:    qrToken,
		Status:     models.StatusAllowed,
		Direction:  dir,
		PersonType: rec.PersonType,
		PersonName: rec.PersonName,
		ClassName:  rec.ClassName,
		RoleLabel:  roleLabel,
		Message:    msg,
		ScannedAt:  localNow,
	}
	v.persistDecision(rec.PersonID, decision)
	return decision
}

func (v *Verifier) persistDecision(personID int64, d models.ScanDecision) {
	_ = v.Store.InsertLocalEvent(models.AccessLog{
		EventUUID:  d.EventUUID,
		PersonType: d.PersonType,
		PersonID:   personID,
		PersonName: d.PersonName,
		ClassName:  d.ClassName,
		Direction:  d.Direction,
		Status:     d.Status,
		DenyReason: d.DenyReason,
		ScannedAt:  d.ScannedAt,
	})
}

func resolveFallbackDirection(dirMode string) string {
	if dirMode == models.DirectionOut {
		return models.DirectionOut
	}
	return models.DirectionIn
}

func formatRoleLabel(pType, relation string) string {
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
