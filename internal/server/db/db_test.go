package db

import (
	"path/filepath"
	"testing"
	"time"

	"wejscia/internal/models"
	"wejscia/internal/rules"
)

func TestStoreLifecycleAndTimeline(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer store.Close()

	classID, err := store.CreateClass("1A", "Klasa testowa")
	if err != nil {
		t.Fatalf("create class: %v", err)
	}

	stID, err := store.CreateStudent(models.Student{
		ClassID:   classID,
		FirstName: "Jan",
		LastName:  "Kowalski",
		Email:     "jan@sosnowa.it",
		QRActive:  true,
	})
	if err != nil {
		t.Fatalf("create student: %v", err)
	}

	term, err := store.PairTerminal("ABC123", "Portiernia", "Parter", models.DirectionAuto)
	if err != nil {
		t.Fatalf("pair terminal: %v", err)
	}

	snap, err := store.BuildSyncSnapshot(term)
	if err != nil {
		t.Fatalf("build snapshot: %v", err)
	}
	if len(snap.Tokens) != 1 || snap.Tokens[0].PersonName != "Jan Kowalski" {
		t.Fatalf("unexpected snapshot tokens: %+v", snap.Tokens)
	}

	loc := rules.WarsawLocation()
	today := time.Now().In(loc)
	dateStr := today.Format("2006-01-02")
	inTime := time.Date(today.Year(), today.Month(), today.Day(), 8, 15, 0, 0, loc)
	outTime := time.Date(today.Year(), today.Month(), today.Day(), 14, 45, 0, 0, loc)

	batch := models.TerminalLogBatch{
		Events: []models.AccessLog{
			{EventUUID: "uuid-1", PersonType: models.PersonTypeStudent, PersonID: stID, PersonName: "Jan Kowalski", ClassName: "1A", Direction: models.DirectionIn, Status: models.StatusAllowed, ScannedAt: inTime},
			{EventUUID: "uuid-2", PersonType: models.PersonTypeStudent, PersonID: stID, PersonName: "Jan Kowalski", ClassName: "1A", Direction: models.DirectionOut, Status: models.StatusAllowed, ScannedAt: outTime},
		},
	}
	inserted, err := store.InsertAccessLogBatch(term.ID, batch)
	if err != nil || inserted != 2 {
		t.Fatalf("expected 2 inserted, got %d (err=%v)", inserted, err)
	}

	// Idempotent deduplication check
	insertedDup, err := store.InsertAccessLogBatch(term.ID, batch)
	if err != nil || insertedDup != 0 {
		t.Fatalf("expected 0 inserted on duplicate batch, got %d (err=%v)", insertedDup, err)
	}

	timeline, err := store.BuildAttendanceTimeline(dateStr, classID)
	if err != nil || len(timeline) != 1 || len(timeline[0].Segments) != 1 {
		t.Fatalf("expected 1 timeline segment, got %+v (err=%v)", timeline, err)
	}
}
