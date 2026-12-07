package handlers

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"wejscia/internal/models"
	"wejscia/internal/server/auth"
	"wejscia/internal/server/db"
	"wejscia/internal/server/media"
)

type MediaHandler struct {
	Store    *db.Store
	Pages    *PageHandler
	Renderer *Renderer
	Mailer   *media.Mailer
	Wallet   *media.WalletService
}

func (m *MediaHandler) resolveByToken(token string) (*media.BadgeInfo, bool) {
	if st, err := m.Store.GetStudentByToken(token); err == nil {
		return &media.BadgeInfo{
			Token:      st.QRToken,
			FullName:   st.FullName(),
			ClassName:  st.ClassName,
			RoleLabel:  "Uczeń",
			Email:      st.Email,
			PersonType: models.PersonTypeStudent,
		}, true
	}
	if p, err := m.Store.GetParentByToken(token); err == nil {
		return &media.BadgeInfo{
			Token:      p.QRToken,
			FullName:   p.FullName(),
			ClassName:  p.ClassName,
			RoleLabel:  fmt.Sprintf("Rodzic (%s)", p.Relation),
			Email:      p.Email,
			PersonType: models.PersonTypeParent,
		}, true
	}
	if g, err := m.Store.GetGuestPassByToken(token); err == nil {
		return &media.BadgeInfo{
			Token:      g.QRToken,
			FullName:   g.GuestName,
			ClassName:  g.Label,
			RoleLabel:  "Gość",
			PersonType: models.PersonTypeGuest,
		}, true
	}
	return nil, false
}

func (m *MediaHandler) resolveByTypeID(pType string, id int64) (*media.BadgeInfo, int64, bool) {
	switch pType {
	case models.PersonTypeStudent:
		st, err := m.Store.GetStudent(id)
		if err != nil {
			return nil, 0, false
		}
		return &media.BadgeInfo{
			Token:      st.QRToken,
			FullName:   st.FullName(),
			ClassName:  st.ClassName,
			RoleLabel:  "Uczeń",
			Email:      st.Email,
			PersonType: models.PersonTypeStudent,
		}, st.ClassID, true
	case models.PersonTypeParent:
		p, err := m.Store.GetParent(id)
		if err != nil {
			return nil, 0, false
		}
		return &media.BadgeInfo{
			Token:      p.QRToken,
			FullName:   p.FullName(),
			ClassName:  p.ClassName,
			RoleLabel:  fmt.Sprintf("Rodzic (%s)", p.Relation),
			Email:      p.Email,
			PersonType: models.PersonTypeParent,
		}, p.ClassID, true
	case models.PersonTypeGuest:
		g, err := m.Store.GetGuestPass(id)
		if err != nil {
			return nil, 0, false
		}
		return &media.BadgeInfo{
			Token:      g.QRToken,
			FullName:   g.GuestName,
			ClassName:  g.Label,
			RoleLabel:  "Gość",
			PersonType: models.PersonTypeGuest,
		}, 0, true
	}
	return nil, 0, false
}

func (m *MediaHandler) HandleQRRawPNG(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSuffix(chi.URLParam(r, "token"), ".png")
	pngBytes, err := media.GenerateQRPNG(token, 360)
	if err != nil {
		http.Error(w, "Błąd generowania QR", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(pngBytes)
}

func (m *MediaHandler) HandleQRRawSVG(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSuffix(chi.URLParam(r, "token"), ".svg")
	svg, err := media.GenerateQRSVG(token)
	if err != nil {
		http.Error(w, "Błąd generowania SVG", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	_, _ = w.Write([]byte(svg))
}

func (m *MediaHandler) HandleQRBadgePNG(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSuffix(chi.URLParam(r, "token"), ".png")
	info, ok := m.resolveByToken(token)
	if !ok {
		http.NotFound(w, r)
		return
	}
	pngBytes, err := media.GenerateLabeledQRPNG(*info)
	if err != nil {
		http.Error(w, "Błąd generowania karty PNG", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(pngBytes)
}

func (m *MediaHandler) HandlePersonPDF(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	pType := chi.URLParam(r, "type")
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	info, classID, ok := m.resolveByTypeID(pType, id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if classID > 0 && !m.Pages.canAccessClass(u, classID) {
		m.Pages.RenderForbidden(w, r)
		return
	}
	pdfBytes, err := media.GenerateSingleBadgePDF(*info)
	if err != nil {
		http.Error(w, "Błąd generowania PDF", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="karta_%d.pdf"`, id))
	_, _ = w.Write(pdfBytes)
}

func (m *MediaHandler) HandleClassPDF(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	classID, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if !m.Pages.canAccessClass(u, classID) {
		m.Pages.RenderForbidden(w, r)
		return
	}
	cls, err := m.Store.GetClass(classID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	items := m.collectClassBadges(classID)
	pdfBytes, err := media.GenerateClassSheetPDF(cls.Name, items)
	if err != nil {
		http.Error(w, "Błąd generowania PDF klasy", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="klasa_%s_A4.pdf"`, cls.Name))
	_, _ = w.Write(pdfBytes)
}

func (m *MediaHandler) collectClassBadges(classID int64) []media.BadgeInfo {
	var items []media.BadgeInfo
	students, _ := m.Store.ListStudentsByClass(classID)
	for _, st := range students {
		items = append(items, media.BadgeInfo{
			Token:      st.QRToken,
			FullName:   st.FullName(),
			ClassName:  st.ClassName,
			RoleLabel:  "Uczeń",
			Email:      st.Email,
			PersonType: models.PersonTypeStudent,
		})
	}
	parents, _ := m.Store.ListParentsByClass(classID)
	for _, p := range parents {
		items = append(items, media.BadgeInfo{
			Token:      p.QRToken,
			FullName:   p.FullName(),
			ClassName:  p.ClassName,
			RoleLabel:  fmt.Sprintf("Rodzic (%s)", p.Relation),
			Email:      p.Email,
			PersonType: models.PersonTypeParent,
		})
	}
	return items
}

func (m *MediaHandler) HandleSendPersonEmail(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	pType := chi.URLParam(r, "type")
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	info, classID, ok := m.resolveByTypeID(pType, id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if classID > 0 && !m.Pages.canAccessClass(u, classID) {
		m.Pages.RenderForbidden(w, r)
		return
	}
	if err := m.Mailer.SendBadgeEmail(*info); err != nil {
		http.Redirect(w, r, fmt.Sprintf("/klasy/%d?err=%s", classID, "Błąd+wysyłki+e-mail:+"+err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/klasy/%d?flash=Wysłano+wiadomość+e-mail+z+kodem+QR", classID), http.StatusSeeOther)
}

func (m *MediaHandler) HandleSendClassEmails(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	classID, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if !m.Pages.canAccessClass(u, classID) {
		m.Pages.RenderForbidden(w, r)
		return
	}
	if !m.Mailer.IsConfigured() {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<div class="rounded-lg border border-rose-200 bg-rose-50 px-4 py-3 text-xs text-rose-900">Serwer SMTP nie jest skonfigurowany w pliku .env.</div>`))
		return
	}

	var withEmail []media.BadgeInfo
	for _, b := range m.collectClassBadges(classID) {
		if strings.TrimSpace(b.Email) != "" {
			withEmail = append(withEmail, b)
		}
	}
	if len(withEmail) == 0 {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<div class="rounded-lg border border-amber-200 bg-amber-50 px-4 py-3 text-xs text-amber-900">Brak osób z podanym adresem e-mail w tej klasie.</div>`))
		return
	}

	jobID := m.Mailer.EnqueueBulk(withEmail)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = fmt.Fprintf(w, `<div hx-get="/api/email/job/%s" hx-trigger="load, every 1s" hx-swap="outerHTML" class="rounded-lg border border-sky-200 bg-sky-50 px-4 py-3 text-xs text-sky-900">Rozpoczynanie wysyłki (%d wiadomości)...</div>`, jobID, len(withEmail))
}

func (m *MediaHandler) HandleEmailJobStatus(w http.ResponseWriter, r *http.Request) {
	jobID := chi.URLParam(r, "jobId")
	job, ok := m.Mailer.GetJob(jobID)
	if !ok {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<div class="text-xs text-slate-500">Nie znaleziono zadania wysyłki.</div>`))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if !job.Done {
		_, _ = fmt.Fprintf(w, `<div hx-get="/api/email/job/%s" hx-trigger="every 1s" hx-swap="outerHTML" class="rounded-lg border border-sky-200 bg-sky-50 px-4 py-3 text-xs text-sky-900">Wysyłanie e-maili: <strong>%d / %d</strong> (błędy: %d)...</div>`, job.ID, job.Sent+job.Failed, job.Total, job.Failed)
		return
	}
	_, _ = fmt.Fprintf(w, `<div class="rounded-lg border border-emerald-200 bg-emerald-50 px-4 py-3 text-xs text-emerald-900">Zakończono wysyłkę: wysłano <strong>%d</strong> z %d wiadomości (błędy: %d).</div>`, job.Sent, job.Total, job.Failed)
}

func (m *MediaHandler) HandlePublicCard(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	info, ok := m.resolveByToken(token)
	if !ok {
		http.NotFound(w, r)
		return
	}
	var googleURL string
	if m.Wallet.IsGoogleConfigured() {
		googleURL, _ = m.Wallet.GenerateGoogleWalletURL(*info)
	}
	m.Renderer.RenderStandalone(w, http.StatusOK, "pwa_card.html", map[string]any{
		"Info":            info,
		"GoogleURL":       googleURL,
		"AppleConfigured": m.Wallet.IsAppleConfigured(),
	})
}

func (m *MediaHandler) HandleAppleWalletPKPass(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSuffix(chi.URLParam(r, "token"), ".pkpass")
	info, ok := m.resolveByToken(token)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if !m.Wallet.IsAppleConfigured() {
		http.Redirect(w, r, "/karta/"+token, http.StatusFound)
		return
	}
	pkBytes, err := m.Wallet.GenerateApplePKPass(*info)
	if err != nil {
		http.Redirect(w, r, "/karta/"+token, http.StatusFound)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.apple.pkpass")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="karta_%s.pkpass"`, token[:8]))
	_, _ = w.Write(pkBytes)
}

func (m *MediaHandler) HandleCSVImport(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	classID, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if !m.Pages.canAccessClass(u, classID) {
		m.Pages.RenderForbidden(w, r)
		return
	}

	_ = r.ParseMultipartForm(4 << 20)
	var content string
	if file, _, err := r.FormFile("csv_file"); err == nil {
		defer file.Close()
		b, _ := io.ReadAll(file)
		content = string(b)
	} else {
		content = r.FormValue("csv_text")
	}

	importedStudents := 0
	importedParents := 0
	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		sep := ";"
		if !strings.Contains(line, ";") && strings.Contains(line, ",") {
			sep = ","
		}
		cols := strings.Split(line, sep)
		if len(cols) < 2 {
			continue
		}
		sFirst := strings.TrimSpace(cols[0])
		sLast := strings.TrimSpace(cols[1])
		if sFirst == "" || sLast == "" || strings.EqualFold(sFirst, "ImięUcznia") {
			continue
		}
		var sEmail string
		if len(cols) >= 3 {
			sEmail = strings.TrimSpace(cols[2])
		}
		stID, err := m.Store.CreateStudent(models.Student{
			ClassID:   classID,
			FirstName: sFirst,
			LastName:  sLast,
			Email:     sEmail,
			QRActive:  true,
		})
		if err != nil {
			continue
		}
		importedStudents++

		if len(cols) >= 5 {
			pFirst := strings.TrimSpace(cols[3])
			pLast := strings.TrimSpace(cols[4])
			if pFirst != "" && pLast != "" {
				rel := "Rodzic"
				if len(cols) >= 6 && strings.TrimSpace(cols[5]) != "" {
					rel = strings.TrimSpace(cols[5])
				}
				var pEmail string
				if len(cols) >= 7 {
					pEmail = strings.TrimSpace(cols[6])
				}
				if _, err := m.Store.CreateParent(models.Parent{
					StudentID: stID,
					FirstName: pFirst,
					LastName:  pLast,
					Relation:  rel,
					Email:     pEmail,
					QRActive:  true,
				}); err == nil {
					importedParents++
				}
			}
		}
	}

	http.Redirect(w, r, fmt.Sprintf("/klasy/%d?flash=Zaimportowano+%d+uczniów+i+%d+rodziców", classID, importedStudents, importedParents), http.StatusSeeOther)
}
