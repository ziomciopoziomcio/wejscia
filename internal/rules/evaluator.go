package rules

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"wejscia/internal/models"
)

// WarsawLocation returns the Europe/Warsaw time.Location, falling back to UTC+1 if tzdata is missing.
func WarsawLocation() *time.Location {
	loc, err := time.LoadLocation("Europe/Warsaw")
	if err != nil {
		return time.FixedZone("CET", 3600)
	}
	return loc
}

// ISOWeekday converts Go's time.Weekday (Sunday=0 .. Saturday=6) to ISO 8601 (Monday=1 .. Sunday=7).
func ISOWeekday(w time.Weekday) int {
	if w == time.Sunday {
		return 7
	}
	return int(w)
}

// ParseDays parses "1,2,3,4,5" into []int{1,2,3,4,5}.
func ParseDays(s string) []int {
	var days []int
	for _, part := range strings.Split(s, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		if n, err := strconv.Atoi(p); err == nil && n >= 1 && n <= 7 {
			days = append(days, n)
		}
	}
	return days
}

// ParseTimeWindowsJSON parses JSON array of TimeWindow.
func ParseTimeWindowsJSON(raw string) []models.TimeWindow {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "[]" || raw == "null" {
		return nil
	}
	var windows []models.TimeWindow
	if err := json.Unmarshal([]byte(raw), &windows); err != nil {
		return nil
	}
	return windows
}

// ResolvePersonRules applies the 3-tier priority hierarchy:
// 1. Individual override (custom_rules_json or PERSON rules)
// 2. Class-level rules (CLASS rules for classID and targetGroup)
// 3. Global school rules (GLOBAL rules for targetGroup)
func ResolvePersonRules(
	customJSON string,
	personRules []models.AccessRule,
	classRules []models.AccessRule,
	globalRules []models.AccessRule,
) []models.TimeWindow {
	if custom := ParseTimeWindowsJSON(customJSON); len(custom) > 0 {
		return custom
	}
	if len(personRules) > 0 {
		return rulesToWindows(personRules)
	}
	if len(classRules) > 0 {
		return rulesToWindows(classRules)
	}
	return rulesToWindows(globalRules)
}

func rulesToWindows(list []models.AccessRule) []models.TimeWindow {
	var out []models.TimeWindow
	for _, r := range list {
		if !r.Active {
			continue
		}
		days := ParseDays(r.DaysOfWeek)
		if len(days) == 0 {
			days = []int{1, 2, 3, 4, 5, 6, 7}
		}
		dir := r.Direction
		if dir == "" {
			dir = models.DirectionBoth
		}
		out = append(out, models.TimeWindow{
			Days:      days,
			StartTime: r.StartTime,
			EndTime:   r.EndTime,
			Direction: dir,
		})
	}
	return out
}

// Evaluate checks if scanning at `now` in `direction` ("IN" or "OUT") is permitted by `windows`.
func Evaluate(windows []models.TimeWindow, now time.Time, direction string) (bool, string) {
	if len(windows) == 0 {
		return false, "Brak zdefiniowanych godzin dostępu"
	}

	localNow := now.In(WarsawLocation())
	today := ISOWeekday(localNow.Weekday())
	hhmm := localNow.Format("15:04")

	var todayWindows []string
	var directionMismatch bool

	for _, w := range windows {
		if !containsDay(w.Days, today) {
			continue
		}
		todayWindows = append(todayWindows, fmt.Sprintf("%s–%s", w.StartTime, w.EndTime))

		if w.StartTime <= hhmm && hhmm <= w.EndTime {
			if w.Direction == models.DirectionBoth || w.Direction == "" || w.Direction == direction {
				return true, ""
			}
			directionMismatch = true
		}
	}

	if directionMismatch {
		if direction == models.DirectionIn {
			return false, "Wejście niedozwolone dla tego kodu w tym oknie czasowym"
		}
		return false, "Wyjście niedozwolone dla tego kodu w tym oknie czasowym"
	}

	if len(todayWindows) == 0 {
		return false, "Brak dostępu w dzisiejszym dniu tygodnia"
	}

	return false, fmt.Sprintf("Poza dozwolonymi godzinami: %s", strings.Join(todayWindows, ", "))
}

func containsDay(days []int, target int) bool {
	if len(days) == 0 {
		return true
	}
	for _, d := range days {
		if d == target {
			return true
		}
	}
	return false
}
