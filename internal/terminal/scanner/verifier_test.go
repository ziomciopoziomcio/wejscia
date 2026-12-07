package scanner

import (
	"path/filepath"
	"testing"
	"time"

	"wejscia/internal/models"
	"wejscia/internal/rules"
	"wejscia/internal/terminal/db"
)

func TestOfflineVerifier(t *testing.T) {
	dir := t.TempDir()
	store, err := db.Open(filepath.Join(dir, "terminal.db"))
	if err != nil {
		t.Fatalf("open terminal db: %v", err)
	}
	defer store.Close()

	snap := &models.SyncSnapshot{
		TerminalID:       1,
		TerminalName:     "Portiernia",
		DefaultDirection: models.DirectionAuto,
		Tokens: []models.SyncTokenRecord{
			{
				QRToken:    "tok-student-1",
				PersonType: models.PersonTypeStudent,
				PersonID:   10,
				PersonName: "Anna Nowak",
				ClassName:  "2B",
				Active:     true,
				Rules: []models.TimeWindow{
					{Days: []int{1, 2, 3, 4, 5, 6, 7}, StartTime: "07:00", EndTime: "20:30", Direction: models.DirectionBoth},
				},
			},
			{
				QRToken:    "tok-inactive",
				PersonType: models.PersonTypeStudent,
				PersonID:   11,
				PersonName: "Piotr Zieliński",
				ClassName:  "2B",
				Active:     false,
			},
		},
	}
	if err := store.ReplaceSnapshot(snap); err != nil {
		t.Fatalf("replace snapshot: %v", err)
	}

	v := NewVerifier(store)
	loc := rules.WarsawLocation()
	t1 := time.Date(2026, 12, 4, 10, 0, 0, 0, loc)

	// 1. First scan -> ALLOWED IN
	d1 := v.VerifyAndRecord("tok-student-1", t1)
	if d1.Status != models.StatusAllowed || d1.Direction != models.DirectionIn || d1.Message != "WEJŚCIE OK" {
		t.Fatalf("unexpected d1: %+v", d1)
	}

	// 2. Scan within 10s -> Debounced
	dBounce := v.VerifyAndRecord("tok-student-1", t1.Add(4*time.Second))
	if !dBounce.Debounced {
		t.Fatalf("expected debounced=true, got %+v", dBounce)
	}

	// 3. Scan after 15s -> ALLOWED OUT (AUTO toggles IN -> OUT)
	d2 := v.VerifyAndRecord("tok-student-1", t1.Add(15*time.Second))
	if d2.Status != models.StatusAllowed || d2.Direction != models.DirectionOut || d2.Message != "WYJŚCIE OK" {
		t.Fatalf("unexpected d2: %+v", d2)
	}

	// 4. Inactive token -> DENIED
	dInactive := v.VerifyAndRecord("tok-inactive", t1)
	if dInactive.Status != models.StatusDenied || dInactive.DenyReason != "Kod nieaktywny" {
		t.Fatalf("unexpected dInactive: %+v", dInactive)
	}

	if pending := store.PendingSyncCount(); pending != 3 {
		t.Fatalf("expected 3 pending events, got %d", pending)
	}
}
