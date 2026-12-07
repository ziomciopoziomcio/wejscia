package rules

import (
	"strings"
	"testing"
	"time"

	"wejscia/internal/models"
)

func TestResolvePersonRulesPriority(t *testing.T) {
	global := []models.AccessRule{{Scope: models.ScopeGlobal, DaysOfWeek: "1,2,3,4,5", StartTime: "07:00", EndTime: "20:00", Direction: models.DirectionBoth, Active: true}}
	classR := []models.AccessRule{{Scope: models.ScopeClass, DaysOfWeek: "1,2,3,4,5", StartTime: "08:00", EndTime: "18:00", Direction: models.DirectionBoth, Active: true}}
	custom := `[{"days":[1,2,3,4,5],"start_time":"09:00","end_time":"12:00","direction":"IN"}]`

	// 1. Custom JSON wins over class and global
	w := ResolvePersonRules(custom, nil, classR, global)
	if len(w) != 1 || w[0].StartTime != "09:00" {
		t.Fatalf("expected custom rule 09:00, got %+v", w)
	}

	// 2. Class wins over global when no custom
	w2 := ResolvePersonRules("[]", nil, classR, global)
	if len(w2) != 1 || w2[0].StartTime != "08:00" {
		t.Fatalf("expected class rule 08:00, got %+v", w2)
	}

	// 3. Global used as fallback
	w3 := ResolvePersonRules("", nil, nil, global)
	if len(w3) != 1 || w3[0].StartTime != "07:00" {
		t.Fatalf("expected global rule 07:00, got %+v", w3)
	}
}

func TestEvaluateTimeWindows(t *testing.T) {
	loc := WarsawLocation()
	// Wednesday 2026-12-02 10:15 CET
	wed1015 := time.Date(2026, 12, 2, 10, 15, 0, 0, loc)
	// Wednesday 2026-12-02 21:30 CET
	wed2130 := time.Date(2026, 12, 2, 21, 30, 0, 0, loc)
	// Sunday 2026-12-06 10:15 CET
	sun1015 := time.Date(2026, 12, 6, 10, 15, 0, 0, loc)

	windows := []models.TimeWindow{
		{Days: []int{1, 2, 3, 4, 5}, StartTime: "07:00", EndTime: "20:30", Direction: models.DirectionBoth},
	}

	if ok, reason := Evaluate(windows, wed1015, models.DirectionIn); !ok {
		t.Fatalf("expected allowed, got %q", reason)
	}

	if ok, reason := Evaluate(windows, wed2130, models.DirectionIn); ok || !strings.Contains(reason, "07:00–20:30") {
		t.Fatalf("expected outside hours denial, got ok=%v reason=%q", ok, reason)
	}

	if ok, reason := Evaluate(windows, sun1015, models.DirectionIn); ok || !strings.Contains(reason, "dniu tygodnia") {
		t.Fatalf("expected weekday denial, got ok=%v reason=%q", ok, reason)
	}
}
