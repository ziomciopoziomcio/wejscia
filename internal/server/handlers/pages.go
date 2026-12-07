package handlers

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"wejscia/internal/models"
	"wejscia/internal/rules"
	"wejscia/internal/server/auth"
	"wejscia/internal/server/db"
)

type PageHandler struct {
	Store    *db.Store
	Renderer *Renderer
}

type baseData struct {
	User  *auth.UserSession
	Nav   string
	Flash string
	Error string
}

func (h *PageHandler) RenderForbidden(w http.ResponseWriter, r *http.Request) {
	h.Renderer.RenderStandalone(w, http.StatusForbidden, "403.html", nil)
}

func (h *PageHandler) canAccessClass(u *auth.UserSession, classID int64) bool {
	if u.IsAdmin() {
		return true
	}
	if !u.IsWychowawca() {
		return false
	}
	ids, err := h.Store.GetManagedClassIDs(u.Sub, u.Email)
	if err != nil {
		return false
	}
	for _, id := range ids {
		if id == classID {
			return true
		}
	}
	return false
}

func (h *PageHandler) accessibleClasses(u *auth.UserSession) ([]models.Class, error) {
	if u.IsAdmin() {
		return h.Store.ListClasses(nil)
	}
	ids, err := h.Store.GetManagedClassIDs(u.Sub, u.Email)
	if err != nil {
		return nil, err
	}
	return h.Store.ListClasses(ids)
}

func (h *PageHandler) dashboardData(u *auth.UserSession) map[string]any {
	today := time.Now().In(rules.WarsawLocation()).Format("2006-01-02")
	occupancy, _ := h.Store.GetCurrentOccupancy(today)
	recentLogs, _ := h.Store.ListAccessLogs(db.LogFilter{Date: today, Limit: 30})
	terms, _ := h.Store.ListTerminals()
	onlineCount := 0
	for _, t := range terms {
		if t.IsOnline {
			onlineCount++
		}
	}
	return map[string]any{
		"User":            u,
		"Nav":             "dashboard",
		"Occupancy":       occupancy,
		"RecentLogs":      recentLogs,
		"OnlineTerminals": onlineCount,
		"TotalTerminals":  len(terms),
	}
}

func (h *PageHandler) HandleDashboard(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	h.Renderer.RenderPage(w, "dashboard.html", h.dashboardData(u))
}

func (h *PageHandler) HandleDashboardPartial(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	h.Renderer.RenderPartial(w, "dashboard_partial", h.dashboardData(u))
}

// --- Classes ---

func (h *PageHandler) HandleListClasses(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	classes, err := h.accessibleClasses(u)
	if err != nil {
		http.Error(w, "Błąd odczytu klas", http.StatusInternalServerError)
		return
	}
	h.Renderer.RenderPage(w, "classes.html", map[string]any{
		"User":    u,
		"Nav":     "classes",
		"Classes": classes,
		"Flash":   r.URL.Query().Get("flash"),
		"Error":   r.URL.Query().Get("err"),
	})
}

func (h *PageHandler) HandleCreateClass(w http.ResponseWriter, r *http.Request) {
	name := r.FormValue("name")
	desc := r.FormValue("description")
	if strings.TrimSpace(name) == "" {
		http.Redirect(w, r, "/klasy?err=Nazwa+klasy+jest+wymagana", http.StatusSeeOther)
		return
	}
	if _, err := h.Store.CreateClass(name, desc); err != nil {
		http.Redirect(w, r, "/klasy?err=Nie+udało+się+utworzyć+klasy", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/klasy?flash=Dodano+klasę", http.StatusSeeOther)
}

func (h *PageHandler) HandleDeleteClass(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	_ = h.Store.DeleteClass(id)
	http.Redirect(w, r, "/klasy?flash=Usunięto+klasę", http.StatusSeeOther)
}

func (h *PageHandler) HandleClassDetail(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	classID, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if !h.canAccessClass(u, classID) {
		h.RenderForbidden(w, r)
		return
	}
	cls, err := h.Store.GetClass(classID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	students, _ := h.Store.ListStudentsByClass(classID)
	parents, _ := h.Store.ListParentsByClass(classID)
	managers, _ := h.Store.ListClassManagers(classID)
	classRules, _ := h.Store.ListAccessRules(models.ScopeClass, classID)
	knownUsers, _ := h.Store.ListKnownUsers()

	h.Renderer.RenderPage(w, "class_detail.html", map[string]any{
		"User":       u,
		"Nav":        "classes",
		"Class":      cls,
		"Students":   students,
		"Parents":    parents,
		"Managers":   managers,
		"ClassRules": classRules,
		"KnownUsers": knownUsers,
		"Flash":      r.URL.Query().Get("flash"),
		"Error":      r.URL.Query().Get("err"),
	})
}

func (h *PageHandler) HandleAddClassManager(w http.ResponseWriter, r *http.Request) {
	classID, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	knownSub := strings.TrimSpace(r.FormValue("known_sub"))
	email := strings.TrimSpace(r.FormValue("user_email"))
	name := strings.TrimSpace(r.FormValue("user_name"))

	if knownSub != "" {
		users, _ := h.Store.ListKnownUsers()
		for _, ku := range users {
			if ku.Sub == knownSub {
				email = ku.Email
				name = ku.Name
				break
			}
		}
	}

	if knownSub == "" && email == "" {
		http.Redirect(w, r, fmt.Sprintf("/klasy/%d?err=Podaj+użytkownika+lub+e-mail", classID), http.StatusSeeOther)
		return
	}
	_ = h.Store.AssignClassManager(models.ClassManager{
		ClassID:   classID,
		UserSub:   knownSub,
		UserEmail: email,
		UserName:  name,
	})
	http.Redirect(w, r, fmt.Sprintf("/klasy/%d?flash=Przypisano+wychowawcę", classID), http.StatusSeeOther)
}

func (h *PageHandler) HandleRemoveClassManager(w http.ResponseWriter, r *http.Request) {
	classID, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	mgrID, _ := strconv.ParseInt(chi.URLParam(r, "mgrId"), 10, 64)
	_ = h.Store.RemoveClassManager(mgrID)
	http.Redirect(w, r, fmt.Sprintf("/klasy/%d?flash=Usunięto+opiekuna", classID), http.StatusSeeOther)
}

// --- Students & Parents ---

func (h *PageHandler) HandleAddStudent(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	classID, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if !h.canAccessClass(u, classID) {
		h.RenderForbidden(w, r)
		return
	}
	_, err := h.Store.CreateStudent(models.Student{
		ClassID:   classID,
		FirstName: r.FormValue("first_name"),
		LastName:  r.FormValue("last_name"),
		Email:     r.FormValue("email"),
		QRActive:  true,
	})
	if err != nil {
		http.Redirect(w, r, fmt.Sprintf("/klasy/%d?err=Błąd+dodawania+ucznia", classID), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/klasy/%d?flash=Dodano+ucznia", classID), http.StatusSeeOther)
}

func (h *PageHandler) HandleToggleStudent(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	st, err := h.Store.GetStudent(id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if !h.canAccessClass(u, st.ClassID) {
		h.RenderForbidden(w, r)
		return
	}
	_ = h.Store.ToggleStudentQR(id, !st.QRActive)
	http.Redirect(w, r, fmt.Sprintf("/klasy/%d", st.ClassID), http.StatusSeeOther)
}

func (h *PageHandler) HandleRegenerateStudent(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	st, err := h.Store.GetStudent(id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if !h.canAccessClass(u, st.ClassID) {
		h.RenderForbidden(w, r)
		return
	}
	_, _ = h.Store.RegenerateStudentToken(id)
	http.Redirect(w, r, fmt.Sprintf("/klasy/%d?flash=Wygenerowano+nowy+kod+QR", st.ClassID), http.StatusSeeOther)
}

func (h *PageHandler) HandleUpdateStudentRules(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	st, err := h.Store.GetStudent(id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if !h.canAccessClass(u, st.ClassID) {
		h.RenderForbidden(w, r)
		return
	}
	raw := strings.TrimSpace(r.FormValue("custom_rules_json"))
	if raw == "" {
		raw = "[]"
	}
	_ = h.Store.UpdateStudentCustomRules(id, raw)
	http.Redirect(w, r, fmt.Sprintf("/klasy/%d?flash=Zapisano+indywidualne+godziny", st.ClassID), http.StatusSeeOther)
}

func (h *PageHandler) HandleDeleteStudent(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	st, err := h.Store.GetStudent(id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if !h.canAccessClass(u, st.ClassID) {
		h.RenderForbidden(w, r)
		return
	}
	_ = h.Store.DeleteStudent(id)
	http.Redirect(w, r, fmt.Sprintf("/klasy/%d?flash=Usunięto+ucznia", st.ClassID), http.StatusSeeOther)
}

func (h *PageHandler) HandleAddParent(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	classID, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if !h.canAccessClass(u, classID) {
		h.RenderForbidden(w, r)
		return
	}
	studentID, _ := strconv.ParseInt(r.FormValue("student_id"), 10, 64)
	_, err := h.Store.CreateParent(models.Parent{
		StudentID: studentID,
		FirstName: r.FormValue("first_name"),
		LastName:  r.FormValue("last_name"),
		Relation:  r.FormValue("relation"),
		Email:     r.FormValue("email"),
		QRActive:  true,
	})
	if err != nil {
		http.Redirect(w, r, fmt.Sprintf("/klasy/%d?err=Błąd+dodawania+rodzica", classID), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/klasy/%d?flash=Dodano+rodzica", classID), http.StatusSeeOther)
}

func (h *PageHandler) HandleToggleParent(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	p, err := h.Store.GetParent(id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if !h.canAccessClass(u, p.ClassID) {
		h.RenderForbidden(w, r)
		return
	}
	_ = h.Store.ToggleParentQR(id, !p.QRActive)
	http.Redirect(w, r, fmt.Sprintf("/klasy/%d", p.ClassID), http.StatusSeeOther)
}

func (h *PageHandler) HandleRegenerateParent(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	p, err := h.Store.GetParent(id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if !h.canAccessClass(u, p.ClassID) {
		h.RenderForbidden(w, r)
		return
	}
	_, _ = h.Store.RegenerateParentToken(id)
	http.Redirect(w, r, fmt.Sprintf("/klasy/%d?flash=Wygenerowano+nowy+kod+QR", p.ClassID), http.StatusSeeOther)
}

func (h *PageHandler) HandleUpdateParentRules(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	p, err := h.Store.GetParent(id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if !h.canAccessClass(u, p.ClassID) {
		h.RenderForbidden(w, r)
		return
	}
	raw := strings.TrimSpace(r.FormValue("custom_rules_json"))
	if raw == "" {
		raw = "[]"
	}
	_ = h.Store.UpdateParentCustomRules(id, raw)
	http.Redirect(w, r, fmt.Sprintf("/klasy/%d?flash=Zapisano+indywidualne+godziny", p.ClassID), http.StatusSeeOther)
}

func (h *PageHandler) HandleDeleteParent(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	p, err := h.Store.GetParent(id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if !h.canAccessClass(u, p.ClassID) {
		h.RenderForbidden(w, r)
		return
	}
	_ = h.Store.DeleteParent(id)
	http.Redirect(w, r, fmt.Sprintf("/klasy/%d?flash=Usunięto+rodzica", p.ClassID), http.StatusSeeOther)
}

// --- Global & Class Access Rules ---

func (h *PageHandler) HandleListRules(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	list, _ := h.Store.ListAccessRules(models.ScopeGlobal, 0)
	h.Renderer.RenderPage(w, "rules.html", map[string]any{
		"User":  u,
		"Nav":   "rules",
		"Rules": list,
		"Flash": r.URL.Query().Get("flash"),
	})
}

func (h *PageHandler) HandleCreateRule(w http.ResponseWriter, r *http.Request) {
	scope := r.FormValue("scope")
	if scope == "" {
		scope = models.ScopeGlobal
	}
	classID, _ := strconv.ParseInt(r.FormValue("class_id"), 10, 64)
	dir := r.FormValue("direction")
	if dir == "" {
		dir = models.DirectionBoth
	}
	_, _ = h.Store.CreateAccessRule(models.AccessRule{
		Scope:       scope,
		TargetGroup: r.FormValue("target_group"),
		ClassID:     classID,
		DaysOfWeek:  r.FormValue("days_of_week"),
		StartTime:   r.FormValue("start_time"),
		EndTime:     r.FormValue("end_time"),
		Direction:   dir,
		Active:      true,
	})
	redirect := r.URL.Query().Get("redirect")
	if redirect == "" {
		redirect = "/reguly"
	}
	http.Redirect(w, r, redirect, http.StatusSeeOther)
}

func (h *PageHandler) HandleDeleteRule(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	_ = h.Store.DeleteAccessRule(id)
	redirect := r.URL.Query().Get("redirect")
	if redirect == "" {
		redirect = "/reguly"
	}
	http.Redirect(w, r, redirect, http.StatusSeeOther)
}

// --- Logs & Attendance Timeline ---

func (h *PageHandler) buildLogFilter(r *http.Request, u *auth.UserSession) (db.LogFilter, int64, []models.Class) {
	dateStr := r.URL.Query().Get("date")
	if dateStr == "" {
		dateStr = time.Now().In(rules.WarsawLocation()).Format("2006-01-02")
	}
	classID, _ := strconv.ParseInt(r.URL.Query().Get("class_id"), 10, 64)
	classes, _ := h.accessibleClasses(u)

	var className string
	var allowedNames []string
	if !u.IsAdmin() {
		allowedNames = make([]string, 0, len(classes))
		for _, c := range classes {
			allowedNames = append(allowedNames, c.Name)
		}
	}
	if classID > 0 {
		for _, c := range classes {
			if c.ID == classID {
				className = c.Name
				break
			}
		}
		if className == "" {
			classID = 0
		}
	}

	return db.LogFilter{
		Date:              dateStr,
		ClassName:         className,
		PersonType:        r.URL.Query().Get("person_type"),
		Status:            r.URL.Query().Get("status"),
		Search:            r.URL.Query().Get("q"),
		AllowedClassNames: allowedNames,
		Limit:             300,
	}, classID, classes
}

func (h *PageHandler) HandleLogs(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	filter, classID, classes := h.buildLogFilter(r, u)
	logs, _ := h.Store.ListAccessLogs(filter)

	var timeline []db.TimelineRow
	if classID > 0 {
		timeline, _ = h.Store.BuildAttendanceTimeline(filter.Date, classID)
	}

	h.Renderer.RenderPage(w, "logs.html", map[string]any{
		"User":             u,
		"Nav":              "logs",
		"Classes":          classes,
		"Logs":             logs,
		"Timeline":         timeline,
		"FilterDate":       filter.Date,
		"FilterClassID":    classID,
		"FilterPersonType": filter.PersonType,
		"FilterStatus":     filter.Status,
		"FilterSearch":     filter.Search,
	})
}

func (h *PageHandler) HandleLogsExportCSV(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	filter, _, _ := h.buildLogFilter(r, u)
	filter.Limit = 5000
	logs, _ := h.Store.ListAccessLogs(filter)

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="logi_%s.csv"`, filter.Date))
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF}) // UTF-8 BOM for Excel

	cw := csv.NewWriter(w)
	cw.Comma = ';'
	_ = cw.Write([]string{"Data i czas", "Osoba", "Typ", "Klasa", "Kierunek", "Status", "Powód odmowy", "Terminal"})
	loc := rules.WarsawLocation()
	for _, l := range logs {
		_ = cw.Write([]string{
			l.ScannedAt.In(loc).Format("2006-01-02 15:04:05"),
			l.PersonName,
			l.PersonType,
			l.ClassName,
			l.Direction,
			l.Status,
			l.DenyReason,
			l.Terminal,
		})
	}
	cw.Flush()
}

// --- Guest Passes ---

func (h *PageHandler) HandleListGuests(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	guests, _ := h.Store.ListGuestPasses()
	today := time.Now().In(rules.WarsawLocation()).Format("2006-01-02")
	h.Renderer.RenderPage(w, "guests.html", map[string]any{
		"User":   u,
		"Nav":    "guests",
		"Guests": guests,
		"Today":  today,
	})
}

func (h *PageHandler) HandleCreateGuest(w http.ResponseWriter, r *http.Request) {
	loc := rules.WarsawLocation()
	vf, err := time.ParseInLocation("2006-01-02", r.FormValue("valid_from"), loc)
	if err != nil {
		vf = time.Now().In(loc)
	}
	vu, err := time.ParseInLocation("2006-01-02", r.FormValue("valid_until"), loc)
	if err != nil {
		vu = vf
	}
	vu = vu.Add(23*time.Hour + 59*time.Minute + 59*time.Second)

	startT := r.FormValue("start_time")
	if startT == "" {
		startT = "07:00"
	}
	endT := r.FormValue("end_time")
	if endT == "" {
		endT = "21:00"
	}
	hoursJSON := fmt.Sprintf(`[{"days":[1,2,3,4,5,6,7],"start_time":%q,"end_time":%q,"direction":"BOTH"}]`, startT, endT)

	_, _ = h.Store.CreateGuestPass(models.GuestPass{
		Label:            r.FormValue("label"),
		GuestName:        r.FormValue("guest_name"),
		ValidFrom:        vf,
		ValidUntil:       vu,
		AllowedHoursJSON: hoursJSON,
		Active:           true,
	})
	http.Redirect(w, r, "/goscie", http.StatusSeeOther)
}

func (h *PageHandler) HandleToggleGuest(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	g, err := h.Store.GetGuestPass(id)
	if err == nil {
		_ = h.Store.ToggleGuestPass(id, !g.Active)
	}
	http.Redirect(w, r, "/goscie", http.StatusSeeOther)
}

func (h *PageHandler) HandleDeleteGuest(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	_ = h.Store.DeleteGuestPass(id)
	http.Redirect(w, r, "/goscie", http.StatusSeeOther)
}

// --- Terminals ---

func (h *PageHandler) HandleListTerminals(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	terms, _ := h.Store.ListTerminals()
	h.Renderer.RenderPage(w, "terminals.html", map[string]any{
		"User":      u,
		"Nav":       "terminals",
		"Terminals": terms,
		"Flash":     r.URL.Query().Get("flash"),
	})
}

func (h *PageHandler) HandlePairTerminal(w http.ResponseWriter, r *http.Request) {
	code := r.FormValue("pairing_code")
	name := r.FormValue("name")
	loc := r.FormValue("location")
	dir := r.FormValue("default_direction")
	_, err := h.Store.PairTerminal(code, name, loc, dir)
	if err != nil {
		http.Redirect(w, r, "/terminale", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/terminale?flash=Sparowano+terminal", http.StatusSeeOther)
}

func (h *PageHandler) HandleDeleteTerminal(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	_ = h.Store.DeleteTerminal(id)
	http.Redirect(w, r, "/terminale?flash=Usunięto+terminal", http.StatusSeeOther)
}
