package handlers

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"wejscia/internal/models"
	"wejscia/internal/server/auth"
)

func NewRouter(
	authMgr *auth.Manager,
	pages *PageHandler,
	termAPI *TerminalAPI,
	mediaH *MediaHandler,
) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(middleware.RealIP)

	// Healthcheck
	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})

	// OIDC Auth
	r.Get("/auth/login", authMgr.HandleLogin)
	r.Get("/auth/callback", authMgr.HandleCallback)
	r.Get("/auth/logout", authMgr.HandleLogout)

	// Public mobile card & wallet & QR image endpoints (capability-token URLs)
	r.Get("/karta/{token}", mediaH.HandlePublicCard)
	r.Get("/api/qr/raw/{token}", mediaH.HandleQRRawPNG)
	r.Get("/api/qr/raw/{token}.png", mediaH.HandleQRRawPNG)
	r.Get("/api/qr/raw/{token}.svg", mediaH.HandleQRRawSVG)
	r.Get("/api/qr/badge/{token}", mediaH.HandleQRBadgePNG)
	r.Get("/api/qr/badge/{token}.png", mediaH.HandleQRBadgePNG)
	r.Get("/api/wallet/apple/{token}", mediaH.HandleAppleWalletPKPass)
	r.Get("/api/wallet/apple/{token}.pkpass", mediaH.HandleAppleWalletPKPass)

	// Terminal Sync & Pairing API
	r.Post("/api/terminal/pair/register", termAPI.HandlePairRegister)
	r.Get("/api/terminal/pair/poll", termAPI.HandlePairPoll)
	r.Get("/api/terminal/sync", termAPI.HandleSync)
	r.Post("/api/terminal/logs", termAPI.HandleLogs)

	// Authenticated Web UI
	r.Group(func(r chi.Router) {
		r.Use(authMgr.RequireAuth)

		// Dashboard (Admin, Wychowawca, Portier)
		r.Get("/", pages.HandleDashboard)
		r.Get("/partials/dashboard", pages.HandleDashboardPartial)

		// Classes & Logs (Admin, Wychowawca)
		r.Group(func(r chi.Router) {
			r.Use(authMgr.RequireRoles(models.RoleAdmin, models.RoleWychowawca))

			r.Get("/klasy", pages.HandleListClasses)
			r.Get("/klasy/{id}", pages.HandleClassDetail)
			r.Post("/klasy/{id}/uczniowie", pages.HandleAddStudent)
			r.Post("/klasy/{id}/rodzice", pages.HandleAddParent)
			r.Post("/klasy/{id}/import-csv", mediaH.HandleCSVImport)

			r.Post("/uczniowie/{id}/toggle", pages.HandleToggleStudent)
			r.Post("/uczniowie/{id}/regeneruj", pages.HandleRegenerateStudent)
			r.Post("/uczniowie/{id}/reguly", pages.HandleUpdateStudentRules)
			r.Post("/uczniowie/{id}/usun", pages.HandleDeleteStudent)

			r.Post("/rodzice/{id}/toggle", pages.HandleToggleParent)
			r.Post("/rodzice/{id}/regeneruj", pages.HandleRegenerateParent)
			r.Post("/rodzice/{id}/reguly", pages.HandleUpdateParentRules)
			r.Post("/rodzice/{id}/usun", pages.HandleDeleteParent)

			r.Get("/api/pdf/osoba/{type}/{id}", mediaH.HandlePersonPDF)
			r.Get("/api/pdf/klasa/{id}", mediaH.HandleClassPDF)
			r.Post("/api/email/osoba/{type}/{id}", mediaH.HandleSendPersonEmail)
			r.Post("/api/email/klasa/{id}", mediaH.HandleSendClassEmails)
			r.Get("/api/email/job/{jobId}", mediaH.HandleEmailJobStatus)

			r.Get("/logi", pages.HandleLogs)
			r.Get("/logi/export.csv", pages.HandleLogsExportCSV)
		})

		// Admin-only routes
		r.Group(func(r chi.Router) {
			r.Use(authMgr.RequireRoles(models.RoleAdmin))

			r.Post("/klasy", pages.HandleCreateClass)
			r.Post("/klasy/{id}/usun", pages.HandleDeleteClass)
			r.Post("/klasy/{id}/opiekunowie", pages.HandleAddClassManager)
			r.Post("/klasy/{id}/opiekunowie/{mgrId}/usun", pages.HandleRemoveClassManager)

			r.Get("/reguly", pages.HandleListRules)
			r.Post("/reguly", pages.HandleCreateRule)
			r.Post("/reguly/{id}/usun", pages.HandleDeleteRule)

			r.Get("/goscie", pages.HandleListGuests)
			r.Post("/goscie", pages.HandleCreateGuest)
			r.Post("/goscie/{id}/toggle", pages.HandleToggleGuest)
			r.Post("/goscie/{id}/usun", pages.HandleDeleteGuest)

			r.Get("/terminale", pages.HandleListTerminals)
			r.Post("/terminale/paruj", pages.HandlePairTerminal)
			r.Post("/terminale/{id}/usun", pages.HandleDeleteTerminal)
		})
	})

	return r
}
