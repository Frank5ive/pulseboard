// Package ui serves the server-rendered web interface (html/template pages).
//
// Pages are plain HTML that works without JavaScript. A small script
// (internal/web/static/app.js) upgrades links and forms to swap pages in place,
// open forms in dialogs, and add drag-and-drop and the command palette.
package ui

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"pulseboard/internal/md"
	"pulseboard/internal/store"
)

//go:embed templates/*.gohtml
var tplFS embed.FS

// UI renders pages for the store.
type UI struct {
	db   *store.DB
	log  *slog.Logger
	mu   sync.Mutex
	tpls map[string]*template.Template
	fsys fs.FS // overridable for live template editing
}

// Mount registers every page route on mux and returns the not-found page
// handler for the server to use on unmatched paths. tplDir, when non-empty, loads
// templates from disk on each request (development).
func Mount(mux *http.ServeMux, db *store.DB, log *slog.Logger, tplDir string) http.HandlerFunc {
	u := &UI{db: db, log: log, tpls: map[string]*template.Template{}}
	if tplDir != "" {
		u.fsys = dirFS(tplDir)
	}
	u.routes(mux)
	return u.notFound
}

// ---------- templates ----------

func (u *UI) funcs() template.FuncMap {
	return template.FuncMap{
		"icon":     icon,
		"dur":      fmtDur,
		"clock":    fmtClock,
		"rel":      relDay,
		"short":    fmtShort,
		"hm":       func(ts string) string { return clip(ts, 11, 16) },
		"day":      func(ts string) string { return clip(ts, 0, 10) },
		"md":       md.Render,
		"plain":    md.Plain,
		"add":      func(a, b int) int { return a + b },
		"mul":      func(a float64, b float64) float64 { return a * b },
		"pctOf":    pctOf,
		"hours":    func(sec int64) string { return strconv.FormatFloat(float64(sec)/3600, 'f', 1, 64) },
		"round":    func(f float64) int { return int(f + .5) },
		"pf":       func(f float64) string { return strconv.FormatFloat(f, 'f', 1, 64) },
		"q":        url.QueryEscape,
		"eq64":     func(a, b int64) bool { return a == b },
		"str":      func(v any) string { return fmt.Sprint(v) },
		"upper1":   func(s string) string { return strings.ToUpper(s[:1]) + s[1:] },
		"cssColor": cssColor,
		"list":     func(a ...string) []string { return a },
		"mul64":    func(a int, b int64) int64 { return int64(a) * b },
	}
}

func (u *UI) tpl(page string) (*template.Template, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if t, ok := u.tpls[page]; ok && u.fsys == nil {
		return t, nil
	}
	var fsys fs.FS = tplFS
	prefix := "templates/"
	if u.fsys != nil { // development: templates read straight from disk on every request
		fsys, prefix = u.fsys, ""
	}
	t, err := template.New("layout").Funcs(u.funcs()).ParseFS(fsys, prefix+"layout.gohtml", prefix+page+".gohtml")
	if err != nil {
		return nil, err
	}
	u.tpls[page] = t
	return t, nil
}

// render executes a page template inside the layout. status 0 means 200.
func (u *UI) render(w http.ResponseWriter, r *http.Request, page string, status int, data any) {
	t, err := u.tpl(page)
	if err != nil {
		u.log.Error("template", "page", page, "err", err)
		http.Error(w, "template error", http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "layout", data); err != nil {
		u.log.Error("render", "page", page, "err", err)
		http.Error(w, "render error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if status != 0 {
		w.WriteHeader(status)
	}
	_, _ = buf.WriteTo(w)
}

// fragment executes one named template (no layout) for in-page fetches.
func (u *UI) fragment(w http.ResponseWriter, page, name string, data any) {
	t, err := u.tpl(page)
	if err != nil {
		http.Error(w, "template error", http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, name, data); err != nil {
		u.log.Error("fragment", "page", page, "err", err)
		http.Error(w, "render error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}

// ---------- shared page data ----------

// Base is embedded in every page's data.
type Base struct {
	Title, Crumb, Active string
	Path                 string // current URL, used for "next" redirects
	Timer                *TimerView
	Flash                *Flash
	Error                string
}

// TimerView describes the running timer for the dock.
type TimerView struct {
	Name     string
	TicketID int64
	StartMS  int64
}

// Flash is a one-shot message shown after a redirect.
type Flash struct {
	Msg string
	Bad bool
}

func (u *UI) base(w http.ResponseWriter, r *http.Request, title, active string) Base {
	b := Base{Title: title, Active: active, Path: safeNext(r.URL.RequestURI())}
	if e, ok, err := u.db.RunningTimer(); err == nil && ok {
		name := e.TicketTitle
		if name == "" {
			name = e.Project
		}
		b.Timer = &TimerView{Name: name, TicketID: e.TicketID, StartMS: u.db.Now().Add(-time.Duration(e.DurationSec) * time.Second).UnixMilli()}
	}
	if c, err := r.Cookie("pb_flash"); err == nil {
		if msg, err := url.QueryUnescape(c.Value); err == nil && msg != "" {
			bad := strings.HasPrefix(msg, "!")
			b.Flash = &Flash{Msg: strings.TrimPrefix(msg, "!"), Bad: bad}
		}
		http.SetCookie(w, &http.Cookie{Name: "pb_flash", Path: "/", MaxAge: -1})
	}
	return b
}

func flash(w http.ResponseWriter, msg string, bad bool) {
	if bad {
		msg = "!" + msg
	}
	http.SetCookie(w, &http.Cookie{Name: "pb_flash", Value: url.QueryEscape(msg), Path: "/", MaxAge: 30, HttpOnly: true, SameSite: http.SameSiteLaxMode})
}

// safeNext only allows same-site relative paths (no open redirects).
func safeNext(next string) string {
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\\\r\n") {
		return ""
	}
	return next
}

func redirectBack(w http.ResponseWriter, r *http.Request, fallback, msg string) {
	if msg != "" {
		flash(w, msg, false)
	}
	next := safeNext(r.FormValue("next"))
	if next == "" {
		next = fallback
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

// fail turns a store/validation error into a user-facing message and status.
func fail(err error) (int, string) {
	switch {
	case errors.Is(err, store.ErrInvalid):
		return http.StatusBadRequest, strings.TrimPrefix(err.Error(), store.ErrInvalid.Error()+": ")
	case errors.Is(err, store.ErrNotFound):
		return http.StatusNotFound, "That item no longer exists."
	}
	return http.StatusInternalServerError, "Something went wrong. Please try again."
}

func (u *UI) notFound(w http.ResponseWriter, r *http.Request) {
	d := struct{ Base }{u.base(w, r, "Not found", "")}
	u.render(w, r, "notfound", http.StatusNotFound, d)
}

func pathID(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id
}

func formInt(r *http.Request, key string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue(key)), 10, 64)
	return n
}

// ---------- formatting helpers (also exposed to templates) ----------

func clip(s string, from, to int) string {
	if len(s) < to {
		if len(s) > from {
			return s[from:]
		}
		return ""
	}
	return s[from:to]
}

func fmtDur(sec int64) string {
	if sec < 0 {
		sec = 0
	}
	h, m, s := sec/3600, sec%3600/60, sec%60
	switch {
	case h > 0 && m > 0:
		return fmt.Sprintf("%dh %02dm", h, m)
	case h > 0:
		return fmt.Sprintf("%dh", h)
	case m > 0:
		return fmt.Sprintf("%dm", m)
	}
	return fmt.Sprintf("%ds", s)
}

func fmtClock(sec int64) string {
	return fmt.Sprintf("%02d:%02d:%02d", sec/3600, sec%3600/60, sec%60)
}

func fmtShort(ts string) string {
	t, err := store.ParseTime(ts)
	if err != nil {
		return ""
	}
	return t.Format("Jan 2, 3:04 PM")
}

// relDay says how far a timestamp is from today: today, tomorrow, 3d ago, in 4d.
func relDay(ts string) string {
	t, err := store.ParseTime(ts)
	if err != nil {
		return ""
	}
	now := time.Now()
	d0 := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	t0 := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	n := int(t0.Sub(d0).Hours() / 24)
	switch {
	case n == 0:
		return "today"
	case n == 1:
		return "tomorrow"
	case n == -1:
		return "yesterday"
	case n > 0:
		return fmt.Sprintf("in %dd", n)
	}
	return fmt.Sprintf("%dd ago", -n)
}

func pctOf(part, whole float64) float64 {
	if whole <= 0 {
		return 0
	}
	p := part / whole * 100
	if p > 100 {
		return 100
	}
	return p
}

var colorRe = regexp.MustCompile(`^(#[0-9a-fA-F]{3,8}|var\(--[a-z0-9-]+\))$`)

// cssColor lets only #hex and var(--token) colours into style attributes.
func cssColor(c string) template.CSS {
	if colorRe.MatchString(c) {
		return template.CSS(c) //nolint:gosec // validated above
	}
	return "currentColor"
}
