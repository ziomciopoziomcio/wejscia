package handlers

import (
	"html/template"
	"net/http"
	"time"

	"wejscia/internal/models"
	"wejscia/internal/rules"
	"wejscia/internal/server/web"
)

type Renderer struct {
	pages      map[string]*template.Template
	partials   *template.Template
	standalone map[string]*template.Template
}

func NewRenderer() (*Renderer, error) {
	funcs := template.FuncMap{
		"personTypePL": func(pt string) string {
			switch pt {
			case models.PersonTypeStudent:
				return "Uczeń"
			case models.PersonTypeParent:
				return "Rodzic"
			case models.PersonTypeGuest:
				return "Gość"
			default:
				return pt
			}
		},
		"directionPL": func(d string) string {
			switch d {
			case models.DirectionIn:
				return "WEJŚCIE"
			case models.DirectionOut:
				return "WYJŚCIE"
			case models.DirectionBoth:
				return "Wejście i wyjście"
			case models.DirectionAuto:
				return "Automatyczny"
			default:
				return d
			}
		},
		"formatTime": func(t time.Time) string {
			return t.In(rules.WarsawLocation()).Format("15:04:05")
		},
		"formatDate": func(t time.Time) string {
			return t.In(rules.WarsawLocation()).Format("2006-01-02")
		},
		"formatDateTime": func(t time.Time) string {
			return t.In(rules.WarsawLocation()).Format("2006-01-02 15:04:05")
		},
		"formatDateTimePtr": func(t *time.Time) string {
			if t == nil {
				return "—"
			}
			return t.In(rules.WarsawLocation()).Format("2006-01-02 15:04:05")
		},
	}

	r := &Renderer{
		pages:      make(map[string]*template.Template),
		standalone: make(map[string]*template.Template),
	}

	pageFiles := []string{
		"dashboard.html",
		"classes.html",
		"class_detail.html",
		"rules.html",
		"logs.html",
		"guests.html",
		"terminals.html",
	}

	for _, pf := range pageFiles {
		files := []string{"templates/layout.html", "templates/" + pf}
		if pf == "dashboard.html" {
			files = append(files, "templates/dashboard_partial.html")
		}
		tmpl, err := template.New(pf).Funcs(funcs).ParseFS(web.TemplatesFS, files...)
		if err != nil {
			return nil, err
		}
		r.pages[pf] = tmpl
	}

	partials, err := template.New("partials").Funcs(funcs).ParseFS(web.TemplatesFS, "templates/dashboard_partial.html")
	if err != nil {
		return nil, err
	}
	r.partials = partials

	for _, sf := range []string{"403.html", "pwa_card.html"} {
		tmpl, err := template.New(sf).Funcs(funcs).ParseFS(web.TemplatesFS, "templates/"+sf)
		if err != nil {
			return nil, err
		}
		r.standalone[sf] = tmpl
	}

	return r, nil
}

func (r *Renderer) RenderPage(w http.ResponseWriter, name string, data any) {
	tmpl, ok := r.pages[name]
	if !ok {
		http.Error(w, "Szablon nie istnieje", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.ExecuteTemplate(w, "layout", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (r *Renderer) RenderPartial(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := r.partials.ExecuteTemplate(w, name, data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (r *Renderer) RenderStandalone(w http.ResponseWriter, status int, name string, data any) {
	tmpl, ok := r.standalone[name]
	if !ok {
		http.Error(w, "Szablon nie istnieje", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_ = tmpl.Execute(w, data)
}
