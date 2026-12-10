// Package server exposes the JSON API and serves the embedded web UI.
package server

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"pulseboard/internal/analytics"
	"pulseboard/internal/store"
	"pulseboard/internal/ui"
	"pulseboard/internal/web"
)

// Server wires the store and analytics to HTTP.
type Server struct {
	db  *store.DB
	log *slog.Logger
}

// Dev points the server at on-disk UI files so edits show on reload.
type Dev struct {
	Static      fs.FS  // replaces the embedded CSS/JS
	TemplateDir string // replaces the embedded page templates
}

// New returns the HTTP handler: server-rendered pages, static assets and the JSON API.
func New(db *store.DB, log *slog.Logger, dev ...Dev) http.Handler {
	s := &Server{db: db, log: log}
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/projects", s.listProjects)
	mux.HandleFunc("POST /api/projects", s.createProject)
	mux.HandleFunc("PUT /api/projects/{id}", s.updateProject)
	mux.HandleFunc("DELETE /api/projects/{id}", s.deleteByID(db.DeleteProject))

	mux.HandleFunc("GET /api/tickets", s.listTickets)
	mux.HandleFunc("POST /api/tickets", s.createTicket)
	mux.HandleFunc("GET /api/tickets/{id}", s.getTicket)
	mux.HandleFunc("PUT /api/tickets/{id}", s.updateTicket)
	mux.HandleFunc("PATCH /api/tickets/{id}/status", s.patchStatus)
	mux.HandleFunc("DELETE /api/tickets/{id}", s.deleteByID(db.DeleteTicket))

	mux.HandleFunc("GET /api/timer", s.getTimer)
	mux.HandleFunc("POST /api/timer/start", s.startTimer)
	mux.HandleFunc("POST /api/timer/stop", s.stopTimer)
	mux.HandleFunc("GET /api/time-entries", s.listEntries)
	mux.HandleFunc("POST /api/time-entries", s.addEntry)
	mux.HandleFunc("DELETE /api/time-entries/{id}", s.deleteByID(db.DeleteEntry))

	mux.HandleFunc("GET /api/events", s.listEvents)
	mux.HandleFunc("POST /api/events", s.createEvent)
	mux.HandleFunc("PUT /api/events/{id}", s.updateEvent)
	mux.HandleFunc("DELETE /api/events/{id}", s.deleteByID(db.DeleteEvent))

	mux.HandleFunc("GET /api/settings", s.getSettings)
	mux.HandleFunc("PUT /api/settings", s.putSettings)

	mux.HandleFunc("GET /api/analytics/datasets", s.datasets)
	mux.HandleFunc("POST /api/analytics/query", s.query)
	mux.HandleFunc("POST /api/analytics/insights", s.insights)
	mux.HandleFunc("GET /api/analytics/performance", s.performance)

	mux.HandleFunc("GET /api/dashboards", s.listDashboards)
	mux.HandleFunc("POST /api/dashboards", s.saveDashboard(false))
	mux.HandleFunc("PUT /api/dashboards/{id}", s.saveDashboard(true))
	mux.HandleFunc("DELETE /api/dashboards/{id}", s.deleteByID(db.DeleteDashboard))

	static, _ := fs.Sub(web.FS, "static")
	tplDir := ""
	if len(dev) > 0 {
		if dev[0].Static != nil {
			static = dev[0].Static
		}
		tplDir = dev[0].TemplateDir
	}
	mux.Handle("GET /static/", http.StripPrefix("/static/", noCache(http.FileServerFS(static))))
	notFound := ui.Mount(mux, db, log, tplDir)

	// Unmatched non-API paths get the friendly 404 page instead of plain text.
	routed := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := mux.Handler(r); pattern == "" && !strings.HasPrefix(r.URL.Path, "/api/") {
			notFound(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
	return s.middleware(routed)
}

func noCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		next.ServeHTTP(w, r)
	})
}

// middleware adds logging, a body-size cap and basic hardening headers.
func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:")
		if !strings.HasPrefix(r.URL.Path, "/static/") {
			h.Set("Cache-Control", "no-store")
		}
		// Local-only app, but still refuse cross-site writes (CSRF / DNS-rebinding)
		// on every route, including the form posts of the HTML pages.
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if o := r.Header.Get("Origin"); o != "" && !strings.HasSuffix(o, "//"+r.Host) {
				writeErr(w, http.StatusForbidden, "cross-origin request refused")
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		}
		next.ServeHTTP(w, r)
		if strings.HasPrefix(r.URL.Path, "/api/") {
			s.log.Debug("request", "method", r.Method, "path", r.URL.Path, "dur", time.Since(start))
		}
	})
}

// ---------- helpers ----------

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not found")
	case errors.Is(err, store.ErrInvalid), errors.Is(err, analytics.ErrBadQuery):
		writeErr(w, http.StatusBadRequest, err.Error())
	default:
		s.log.Error("request failed", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal error")
	}
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return false
	}
	return true
}

func pathID(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id
}

func (s *Server) deleteByID(fn func(int64) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := fn(pathID(r)); err != nil {
			s.fail(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// ---------- projects ----------

func (s *Server) listProjects(w http.ResponseWriter, r *http.Request) {
	v, err := s.db.ListProjects()
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) {
	var p store.Project
	if !decode(w, r, &p) {
		return
	}
	v, err := s.db.CreateProject(p)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 201, v)
}

func (s *Server) updateProject(w http.ResponseWriter, r *http.Request) {
	var p store.Project
	if !decode(w, r, &p) {
		return
	}
	v, err := s.db.UpdateProject(pathID(r), p)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, v)
}

// ---------- tickets ----------

func (s *Server) listTickets(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	pid, _ := strconv.ParseInt(q.Get("project"), 10, 64)
	v, err := s.db.ListTickets(store.TicketFilter{ProjectID: pid, Status: q.Get("status"), Query: q.Get("q")})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) getTicket(w http.ResponseWriter, r *http.Request) {
	v, err := s.db.GetTicket(pathID(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) createTicket(w http.ResponseWriter, r *http.Request) {
	var t store.Ticket
	if !decode(w, r, &t) {
		return
	}
	t.CreatedAt, t.StartedAt, t.CompletedAt = "", "", "" // server-owned
	v, err := s.db.CreateTicket(t)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 201, v)
}

func (s *Server) updateTicket(w http.ResponseWriter, r *http.Request) {
	var t store.Ticket
	if !decode(w, r, &t) {
		return
	}
	v, err := s.db.UpdateTicket(pathID(r), t)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) patchStatus(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Status string `json:"status"`
	}
	if !decode(w, r, &b) {
		return
	}
	v, err := s.db.SetTicketStatus(pathID(r), b.Status)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, v)
}

// ---------- timer ----------

func (s *Server) getTimer(w http.ResponseWriter, r *http.Request) {
	e, ok, err := s.db.RunningTimer()
	if err != nil {
		s.fail(w, err)
		return
	}
	if !ok {
		writeJSON(w, 200, map[string]any{"running": false})
		return
	}
	writeJSON(w, 200, map[string]any{"running": true, "entry": e})
}

func (s *Server) startTimer(w http.ResponseWriter, r *http.Request) {
	var b struct {
		TicketID  int64  `json:"ticket_id"`
		ProjectID int64  `json:"project_id"`
		Note      string `json:"note"`
	}
	if !decode(w, r, &b) {
		return
	}
	e, err := s.db.StartTimer(b.TicketID, b.ProjectID, b.Note)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 201, map[string]any{"running": true, "entry": e})
}

func (s *Server) stopTimer(w http.ResponseWriter, r *http.Request) {
	e, err := s.db.StopTimer()
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"running": false, "entry": e})
}

func (s *Server) listEntries(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	v, err := s.db.ListEntries(q.Get("from"), q.Get("to"), limit)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) addEntry(w http.ResponseWriter, r *http.Request) {
	var b struct {
		TicketID  int64  `json:"ticket_id"`
		ProjectID int64  `json:"project_id"`
		StartedAt string `json:"started_at"`
		EndedAt   string `json:"ended_at"`
		Note      string `json:"note"`
	}
	if !decode(w, r, &b) {
		return
	}
	e, err := s.db.AddManualEntry(b.TicketID, b.ProjectID, b.StartedAt, b.EndedAt, b.Note)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 201, e)
}

// ---------- events ----------

func (s *Server) listEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, err1 := store.NormTime(q.Get("from"))
	to, err2 := store.NormTime(q.Get("to"))
	if err1 != nil || err2 != nil {
		writeErr(w, 400, "invalid from/to")
		return
	}
	v, err := s.db.ListEvents(from, to)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) createEvent(w http.ResponseWriter, r *http.Request) {
	var e store.Event
	if !decode(w, r, &e) {
		return
	}
	v, err := s.db.CreateEvent(e)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 201, v)
}

func (s *Server) updateEvent(w http.ResponseWriter, r *http.Request) {
	var e store.Event
	if !decode(w, r, &e) {
		return
	}
	v, err := s.db.UpdateEvent(pathID(r), e)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, v)
}

// ---------- settings ----------

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"daily_focus_target_min": s.db.FocusTargetMin()})
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	var b struct {
		DailyFocusTargetMin int `json:"daily_focus_target_min"`
	}
	if !decode(w, r, &b) {
		return
	}
	if b.DailyFocusTargetMin < 15 || b.DailyFocusTargetMin > 1440 {
		writeErr(w, 400, "daily_focus_target_min must be between 15 and 1440")
		return
	}
	if err := s.db.SetSetting("daily_focus_target_min", strconv.Itoa(b.DailyFocusTargetMin)); err != nil {
		s.fail(w, err)
		return
	}
	s.getSettings(w, r)
}

// ---------- analytics ----------

func (s *Server) datasets(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, analytics.Catalog())
}

func (s *Server) query(w http.ResponseWriter, r *http.Request) {
	var q analytics.Query
	if !decode(w, r, &q) {
		return
	}
	res, err := analytics.Run(r.Context(), s.db.DB, q)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, res)
}

func (s *Server) insights(w http.ResponseWriter, r *http.Request) {
	var b struct {
		analytics.Query
		Horizon int `json:"horizon"`
	}
	if !decode(w, r, &b) {
		return
	}
	res, err := analytics.Analyze(r.Context(), s.db.DB, b.Query, b.Horizon)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, res)
}

func (s *Server) performance(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	now := s.db.Now()
	to := now
	from := now.AddDate(0, 0, -29)
	var err error
	if v := q.Get("from"); v != "" {
		if from, err = store.ParseTime(v); err != nil {
			writeErr(w, 400, "invalid from")
			return
		}
	}
	if v := q.Get("to"); v != "" {
		if to, err = store.ParseTime(v); err != nil {
			writeErr(w, 400, "invalid to")
			return
		}
	}
	p, err := analytics.ComputePerformance(r.Context(), s.db.DB, from, to, now, s.db.FocusTargetMin())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, p)
}

// ---------- dashboards ----------

func (s *Server) listDashboards(w http.ResponseWriter, r *http.Request) {
	v, err := s.db.ListDashboards()
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) saveDashboard(update bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var d store.Dashboard
		if !decode(w, r, &d) {
			return
		}
		if !json.Valid([]byte(d.Spec)) && d.Spec != "" {
			writeErr(w, 400, "spec must be valid JSON")
			return
		}
		var id int64
		if update {
			id = pathID(r)
		}
		v, err := s.db.SaveDashboard(id, d)
		if err != nil {
			s.fail(w, err)
			return
		}
		code := 200
		if !update {
			code = 201
		}
		writeJSON(w, code, v)
	}
}
