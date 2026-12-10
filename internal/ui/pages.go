package ui

import (
	"html/template"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"pulseboard/internal/analytics"
	"pulseboard/internal/md"
	"pulseboard/internal/store"
	"pulseboard/internal/viz"
)

var statuses = []struct{ ID, Label string }{{"todo", "To do"}, {"in_progress", "In progress"}, {"review", "In review"}, {"done", "Done"}}

var prios = map[int]struct{ Label, Color string }{
	4: {"Critical", "var(--bad)"}, 3: {"High", "var(--s3)"}, 2: {"Medium", "var(--s1)"}, 1: {"Low", "var(--faint)"},
}

func (u *UI) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/today", http.StatusFound) })
	mux.HandleFunc("GET /today", u.today)
	mux.HandleFunc("POST /settings/goal", u.saveGoal)
	mux.HandleFunc("GET /settings/goal", u.goalForm)

	mux.HandleFunc("GET /projects", u.projects)
	mux.HandleFunc("GET /projects/new", u.projectForm)
	mux.HandleFunc("GET /projects/{id}", u.projectForm)
	mux.HandleFunc("POST /projects", u.projectSave)
	mux.HandleFunc("POST /projects/{id}", u.projectSave)
	mux.HandleFunc("POST /projects/{id}/delete", u.projectDelete)

	mux.HandleFunc("GET /tickets", u.tickets)
	mux.HandleFunc("GET /tickets/new", u.ticketForm)
	mux.HandleFunc("GET /tickets/{id}", u.ticketForm)
	mux.HandleFunc("POST /tickets", u.ticketSave)
	mux.HandleFunc("POST /tickets/{id}", u.ticketSave)
	mux.HandleFunc("POST /tickets/{id}/delete", u.ticketDelete)
	mux.HandleFunc("POST /tickets/{id}/status", u.ticketStatus)

	mux.HandleFunc("GET /time", u.timePage)
	mux.HandleFunc("GET /time/log", u.logForm)
	mux.HandleFunc("POST /time/log", u.logSave)
	mux.HandleFunc("POST /time/{id}/delete", u.entryDelete)
	mux.HandleFunc("POST /timer/start", u.timerStart)
	mux.HandleFunc("POST /timer/stop", u.timerStop)

	mux.HandleFunc("GET /palette", u.palette)
	mux.HandleFunc("POST /md/preview", u.mdPreview)

	mux.HandleFunc("GET /plan", u.plan)
	mux.HandleFunc("GET /plan/new", u.eventForm)
	mux.HandleFunc("GET /plan/{id}", u.eventForm)
	mux.HandleFunc("POST /plan", u.eventSave)
	mux.HandleFunc("POST /plan/{id}", u.eventSave)
	mux.HandleFunc("POST /plan/{id}/delete", u.eventDelete)

	u.insightRoutes(mux)
}

// ====================== Today ======================

// Block is one positioned block on the day timeline.
type Block struct {
	Left, Width float64
	Title, Tip  string
	Color       string
	Done, Live  bool
	Href        string
}

// Strip is the planned-vs-tracked timeline for today.
type Strip struct {
	Planned, Tracked []Block
	NowPct           float64
	ShowNow          bool
	Axis             []string
}

// DriverView is one row of "what moves your score".
type DriverView struct {
	Label, Value, Detail, Color string
	Available                   bool
}

// TodayData feeds today.gohtml.
type TodayData struct {
	Base
	Weekday, DateTxt, Summary string
	Range                     int
	Perf                      analytics.Performance
	Dial, Activity            template.HTML
	DeltaTxt                  string
	DeltaUp                   bool
	GradeColor                string
	Drivers                   []DriverView
	Strip                     Strip
	Next                      []Card
	GoalHours                 string
	Dc                        int
}

func scoreColor(v float64) string {
	switch {
	case v >= 75:
		return "var(--good)"
	case v >= 50:
		return "var(--s3)"
	}
	return "var(--bad)"
}

func (u *UI) today(w http.ResponseWriter, r *http.Request) {
	rng := 30
	if n, _ := strconv.Atoi(r.URL.Query().Get("range")); n == 7 || n == 30 || n == 90 {
		rng = n
	}
	now := u.db.Now()
	from := now.AddDate(0, 0, -(rng - 1))
	perf, err := analytics.ComputePerformance(r.Context(), u.db.DB, from, now, now, u.db.FocusTargetMin())
	if err != nil {
		u.serverError(w, r, err)
		return
	}
	day0 := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	tickets, _ := u.db.ListTickets(store.TicketFilter{})
	events, _ := u.db.ListEvents(day0.Format(store.TimeLayout), day0.AddDate(0, 0, 1).Format(store.TimeLayout))
	entries, _ := u.db.ListEntries(day0.Format("2006-01-02"), "", 100)
	projects, _ := u.db.ListProjects()
	colors := map[int64]string{}
	for _, p := range projects {
		colors[p.ID] = p.Color
	}

	d := TodayData{Base: u.base(w, r, "Today", "today"), Range: rng, Perf: perf, Dc: perf.Completed - perf.CompletedPrev}
	d.Weekday, d.DateTxt = now.Format("Monday"), now.Format("January 2")
	d.Summary = strings.Join(perf.Summary[:min(2, len(perf.Summary))], " ")
	if perf.Overdue > 0 {
		word := "tickets are"
		if perf.Overdue == 1 {
			word = "ticket is"
		}
		d.Summary += " " + strconv.Itoa(perf.Overdue) + " " + word + " overdue."
	}
	d.Dial = viz.Dial(perf.Components, perf.Score)
	d.GradeColor = scoreColor(perf.Score)
	d.DeltaUp = perf.Delta >= 0
	switch {
	case perf.Delta == 0:
		d.DeltaTxt = "No change"
	case perf.Delta > 0:
		d.DeltaTxt = "▲ " + strconv.FormatFloat(perf.Delta, 'f', -1, 64) + " pts"
	default:
		d.DeltaTxt = "▼ " + strconv.FormatFloat(-perf.Delta, 'f', -1, 64) + " pts"
	}
	for _, c := range perf.Components {
		col := "var(--line)"
		if c.Available {
			col = scoreColor(c.Score)
		}
		d.Drivers = append(d.Drivers, DriverView{c.Label, c.Value, c.Detail, col, c.Available})
	}
	d.GoalHours = strconv.FormatFloat(float64(u.db.FocusTargetMin())/60, 'f', -1, 64)
	d.Strip = buildStrip(events, entries, colors, day0, now)

	open := make([]store.Ticket, 0, len(tickets))
	for _, t := range tickets {
		if t.Status != "done" {
			open = append(open, t)
		}
	}
	nowStr := store.Fmt(now)
	sort.SliceStable(open, func(i, j int) bool {
		oi, oj := open[i].DueAt != "" && open[i].DueAt < nowStr, open[j].DueAt != "" && open[j].DueAt < nowStr
		if oi != oj {
			return oi
		}
		if open[i].Priority != open[j].Priority {
			return open[i].Priority > open[j].Priority
		}
		return orDefault(open[i].DueAt, "9") < orDefault(open[j].DueAt, "9")
	})
	if len(open) > 6 {
		open = open[:6]
	}
	var running int64
	if d.Timer != nil {
		running = d.Timer.TicketID
	}
	for _, t := range open {
		d.Next = append(d.Next, makeCard(t, nowStr, running, d.Path))
	}

	act := analytics.Result{Columns: []analytics.Column{
		{Name: "d:day", Label: "Day", Kind: analytics.KindDate, Format: "text"},
		{Label: "Focus hours", Kind: analytics.KindMeasure, Format: "hours"},
		{Label: "Tickets completed", Kind: analytics.KindMeasure, Format: "number"},
	}}
	for _, p := range perf.Daily {
		act.Rows = append(act.Rows, []any{p.Date, p.FocusHours, int64(p.Completed)})
	}
	d.Activity = dual("combo", act, viz.Options{}, 760, 260)
	u.render(w, r, "today", 0, d)
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func buildStrip(events []store.Event, entries []store.TimeEntry, colors map[int64]string, day0, now time.Time) Strip {
	const h0, h1 = 7.0, 20.0
	pos := func(t time.Time) float64 {
		p := (t.Sub(day0).Hours() - h0) / (h1 - h0) * 100
		return max(0, min(100, p))
	}
	var s Strip
	for _, ev := range events {
		st, e1 := mustTime(ev.StartAt), mustTime(ev.EndAt)
		l, wd := pos(st), pos(e1)-pos(st)
		if wd <= 0 {
			continue
		}
		tip := ev.Title + "\n" + fmtShort(ev.StartAt) + " – " + fmtShort(ev.EndAt)
		if ev.Done {
			tip += "\nDone"
		}
		s.Planned = append(s.Planned, Block{Left: l, Width: wd, Title: ev.Title, Tip: tip, Color: ev.Color, Done: ev.Done, Href: "/plan/" + strconv.FormatInt(ev.ID, 10)})
	}
	for _, en := range entries {
		st := mustTime(en.StartedAt)
		end, live := now, en.Running
		if !en.Running {
			end = mustTime(en.EndedAt)
		}
		l := pos(st)
		wd := max(.5, pos(end)-l)
		name := orDefault(en.TicketTitle, en.Project)
		until := "now"
		dur := int64(now.Sub(st).Seconds())
		if !en.Running {
			until, dur = clip(en.EndedAt, 11, 16), en.DurationSec
		}
		title := ""
		if wd > 6 {
			title = name
		}
		s.Tracked = append(s.Tracked, Block{Left: l, Width: wd, Title: title, Tip: name + "\n" + clip(en.StartedAt, 11, 16) + "–" + until + " · " + fmtDur(dur), Color: orDefault(colors[en.ProjectID], "var(--accent)"), Live: live})
	}
	s.NowPct = pos(now)
	s.ShowNow = now.Hour() >= int(h0) && now.Hour() < int(h1)
	for h := int(h0); h <= int(h1); h++ {
		if h%2 == 0 {
			s.Axis = append(s.Axis, strconv.Itoa(h))
		} else {
			s.Axis = append(s.Axis, "")
		}
	}
	return s
}

func mustTime(s string) time.Time {
	t, _ := store.ParseTime(s)
	return t
}

func (u *UI) serverError(w http.ResponseWriter, r *http.Request, err error) {
	u.log.Error("page failed", "path", r.URL.Path, "err", err)
	d := struct {
		Base
		Msg string
	}{u.base(w, r, "Something went wrong", ""), "This page could not load. Try again in a moment."}
	u.render(w, r, "error", http.StatusInternalServerError, d)
}

// ---------- focus goal ----------

type FormPage struct {
	Base
	Error, Next string
	Edit        bool
	Hours       string
}

func (u *UI) goalForm(w http.ResponseWriter, r *http.Request) {
	u.render(w, r, "goal", 0, FormPage{Base: u.base(w, r, "Daily focus goal", "today"), Next: safeNext(r.URL.Query().Get("next")),
		Hours: strconv.FormatFloat(float64(u.db.FocusTargetMin())/60, 'f', -1, 64)})
}

func (u *UI) saveGoal(w http.ResponseWriter, r *http.Request) {
	h, err := strconv.ParseFloat(strings.TrimSpace(r.FormValue("hours")), 64)
	if err != nil || h < 0.25 || h > 24 {
		u.render(w, r, "goal", http.StatusBadRequest, FormPage{Base: u.base(w, r, "Daily focus goal", "today"), Next: r.FormValue("next"), Hours: r.FormValue("hours"),
			Error: "Enter a number of hours between 0.25 and 24."})
		return
	}
	if err := u.db.SetSetting("daily_focus_target_min", strconv.Itoa(int(h*60+.5))); err != nil {
		u.serverError(w, r, err)
		return
	}
	redirectBack(w, r, "/today", "Goal updated")
}

// ====================== Projects ======================

type ProjectsData struct {
	Base
	Projects []ProjectCard
}
type ProjectCard struct {
	store.Project
	Total int
	Pct   float64
	Hours string
}

func (u *UI) projects(w http.ResponseWriter, r *http.Request) {
	ps, err := u.db.ListProjects()
	if err != nil {
		u.serverError(w, r, err)
		return
	}
	d := ProjectsData{Base: u.base(w, r, "Projects", "projects")}
	for _, p := range ps {
		c := ProjectCard{Project: p, Total: p.Open + p.Done, Hours: strconv.FormatFloat(float64(p.SpentSec)/3600, 'f', 1, 64)}
		if c.Total > 0 {
			c.Pct = float64(p.Done) / float64(c.Total) * 100
		}
		d.Projects = append(d.Projects, c)
	}
	u.render(w, r, "projects", 0, d)
}

type ProjectForm struct {
	Base
	Edit  bool
	P     store.Project
	Error string
	Next  string
}

func (u *UI) projectForm(w http.ResponseWriter, r *http.Request) {
	f := ProjectForm{Base: u.base(w, r, "New project", "projects"), P: store.Project{Color: "#3a4bff", Status: "active"}, Next: safeNext(r.URL.Query().Get("next"))}
	if id := pathID(r); id > 0 {
		ps, _ := u.db.ListProjects()
		found := false
		for _, p := range ps {
			if p.ID == id {
				f.P, f.Edit, found = p, true, true
				f.Title = "Edit project"
			}
		}
		if !found {
			u.notFound(w, r)
			return
		}
	}
	u.render(w, r, "projectform", 0, f)
}

func (u *UI) projectSave(w http.ResponseWriter, r *http.Request) {
	p := store.Project{Name: r.FormValue("name"), Key: r.FormValue("key"), Color: r.FormValue("color"), Status: r.FormValue("status"), Description: r.FormValue("description")}
	id := pathID(r)
	var err error
	if id > 0 {
		_, err = u.db.UpdateProject(id, p)
	} else {
		_, err = u.db.CreateProject(p)
	}
	if err != nil {
		code, msg := fail(err)
		p.ID = id
		title := "New project"
		if id > 0 {
			title = "Edit project"
		}
		u.render(w, r, "projectform", code, ProjectForm{Base: u.base(w, r, title, "projects"), Edit: id > 0, P: p, Error: msg, Next: r.FormValue("next")})
		return
	}
	redirectBack(w, r, "/projects", map[bool]string{true: "Project saved", false: "Project created"}[id > 0])
}

func (u *UI) projectDelete(w http.ResponseWriter, r *http.Request) {
	if err := u.db.DeleteProject(pathID(r)); err != nil {
		flash(w, "Could not delete the project.", true)
	} else {
		flash(w, "Project deleted", false)
	}
	http.Redirect(w, r, "/projects", http.StatusSeeOther)
}

// ====================== Tickets ======================

// Card is a ticket prepared for display.
type Card struct {
	store.Ticket
	PrioLabel, PrioColor string
	DueTxt               string
	Late                 bool
	Running              bool
	Note                 string
	ChkDone, ChkTotal    int
	Sub                  string // "1h / 2h" tracked vs estimate, or "1h est"
	Status               string
	StatusLabel          string
	Next                 string // current page, for redirects after card actions
}

func makeCard(t store.Ticket, nowStr string, runningID int64, next string) Card {
	c := Card{Ticket: t, Status: t.Status, Running: runningID == t.ID && runningID != 0, Next: next}
	p := prios[t.Priority]
	c.PrioLabel, c.PrioColor = p.Label, p.Color
	for _, s := range statuses {
		if s.ID == t.Status {
			c.StatusLabel = s.Label
		}
	}
	if t.DueAt != "" {
		if t.Status != "done" && t.DueAt < nowStr {
			c.Late = true
			c.DueTxt = strings.Replace(relDay(t.DueAt), " ago", " late", 1)
		} else {
			c.DueTxt = "due " + relDay(t.DueAt)
		}
	}
	c.Note = md.Plain(t.Description)
	c.ChkDone, c.ChkTotal = md.Tasks(t.Description)
	switch {
	case t.SpentSec > 0 && t.EstimateMin > 0:
		c.Sub = fmtDur(t.SpentSec) + " / " + fmtDur(int64(t.EstimateMin)*60)
	case t.SpentSec > 0:
		c.Sub = fmtDur(t.SpentSec)
	case t.EstimateMin > 0:
		c.Sub = fmtDur(int64(t.EstimateMin)*60) + " est"
	}
	return c
}

// Column is one kanban column.
type Column struct {
	ID, Label string
	Total     int
	Cards     []Card
}

type TicketsData struct {
	Base
	Project  int64
	Q, View  string
	Projects []store.Project
	Columns  []Column
	Rows     []Card
	None     bool
}

func (u *UI) tickets(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	view := "board"
	if q.Get("view") == "list" {
		view = "list"
	}
	pid, _ := strconv.ParseInt(q.Get("project"), 10, 64)
	list, err := u.db.ListTickets(store.TicketFilter{ProjectID: pid, Query: strings.TrimSpace(q.Get("q"))})
	if err != nil {
		u.serverError(w, r, err)
		return
	}
	d := TicketsData{Base: u.base(w, r, "Tickets", "tickets"), Project: pid, Q: q.Get("q"), View: view}
	d.Projects, _ = u.db.ListProjects()
	d.None = len(list) == 0 && pid == 0 && d.Q == ""
	nowStr := store.Fmt(u.db.Now())
	var running int64
	if d.Timer != nil {
		running = d.Timer.TicketID
	}
	if view == "list" {
		for _, t := range list {
			d.Rows = append(d.Rows, makeCard(t, nowStr, running, d.Path))
		}
	} else {
		for _, s := range statuses {
			col := Column{ID: s.ID, Label: s.Label}
			var items []store.Ticket
			for _, t := range list {
				if t.Status == s.ID {
					items = append(items, t)
				}
			}
			col.Total = len(items)
			if s.ID == "done" {
				sort.SliceStable(items, func(i, j int) bool { return items[i].CompletedAt > items[j].CompletedAt })
				if len(items) > 25 {
					items = items[:25]
				}
			}
			for _, t := range items {
				col.Cards = append(col.Cards, makeCard(t, nowStr, running, d.Path))
			}
			d.Columns = append(d.Columns, col)
		}
	}
	u.render(w, r, "tickets", 0, d)
}

type TicketForm struct {
	Base
	Edit     bool
	T        store.Ticket
	DueLocal string
	Projects []store.Project
	Statuses []struct{ ID, Label string }
	Prios    []int
	PrioName map[int]struct{ Label, Color string }
	Preview  template.HTML
	HasText  bool
	Error    string
	Next     string
}

func (u *UI) ticketFormData(w http.ResponseWriter, r *http.Request, t store.Ticket, edit bool, errMsg, next string) TicketForm {
	title := "New ticket"
	if edit {
		title = "Edit ticket"
	}
	ps, _ := u.db.ListProjects()
	active := ps[:0:0]
	for _, p := range ps {
		if p.Status != "archived" || p.ID == t.ProjectID {
			active = append(active, p)
		}
	}
	f := TicketForm{Base: u.base(w, r, title, "tickets"), Edit: edit, T: t, Projects: active, Statuses: statuses, Prios: []int{4, 3, 2, 1}, PrioName: prios,
		Preview: md.Render(t.Description), HasText: strings.TrimSpace(t.Description) != "", Error: errMsg, Next: next}
	f.DueLocal = strings.Replace(clip(t.DueAt, 0, 16), " ", "T", 1)
	return f
}

func (u *UI) ticketForm(w http.ResponseWriter, r *http.Request) {
	next := safeNext(r.URL.Query().Get("next"))
	if id := pathID(r); id > 0 {
		t, err := u.db.GetTicket(id)
		if err != nil {
			u.notFound(w, r)
			return
		}
		u.render(w, r, "ticketform", 0, u.ticketFormData(w, r, t, true, "", next))
		return
	}
	ps, _ := u.db.ListProjects()
	t := store.Ticket{Type: "task", Priority: 2, Status: "todo", EstimateMin: 60}
	for _, p := range ps {
		if p.Status == "active" {
			t.ProjectID = p.ID
			break
		}
	}
	if len(ps) == 0 {
		flash(w, "Create a project first, then add tickets to it.", true)
		http.Redirect(w, r, "/projects/new", http.StatusSeeOther)
		return
	}
	if pid, _ := strconv.ParseInt(r.URL.Query().Get("project"), 10, 64); pid > 0 {
		t.ProjectID = pid
	}
	if s := r.URL.Query().Get("status"); s != "" {
		t.Status = s
	}
	u.render(w, r, "ticketform", 0, u.ticketFormData(w, r, t, false, "", next))
}

func (u *UI) ticketSave(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	est, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("estimate_min")))
	prio, _ := strconv.Atoi(r.FormValue("priority"))
	t := store.Ticket{ProjectID: formInt(r, "project_id"), Title: r.FormValue("title"), Description: r.FormValue("description"), Type: r.FormValue("type"),
		Priority: prio, Status: r.FormValue("status"), EstimateMin: est, DueAt: r.FormValue("due_at"), Tags: r.FormValue("tags")}
	var err error
	if id > 0 {
		_, err = u.db.UpdateTicket(id, t)
	} else {
		_, err = u.db.CreateTicket(t)
	}
	if err != nil {
		code, msg := fail(err)
		t.ID = id
		u.render(w, r, "ticketform", code, u.ticketFormData(w, r, t, id > 0, msg, r.FormValue("next")))
		return
	}
	redirectBack(w, r, "/tickets", map[bool]string{true: "Ticket saved", false: "Ticket created"}[id > 0])
}

func (u *UI) ticketDelete(w http.ResponseWriter, r *http.Request) {
	if err := u.db.DeleteTicket(pathID(r)); err != nil {
		flash(w, "Could not delete the ticket.", true)
	} else {
		flash(w, "Ticket deleted", false)
	}
	redirectBack(w, r, "/tickets", "")
}

// ticketStatus is the drag-and-drop endpoint.
func (u *UI) ticketStatus(w http.ResponseWriter, r *http.Request) {
	if _, err := u.db.SetTicketStatus(pathID(r), r.FormValue("status")); err != nil {
		code, msg := fail(err)
		http.Error(w, msg, code)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ====================== Timer + Time ======================

func (u *UI) timerStart(w http.ResponseWriter, r *http.Request) {
	if _, err := u.db.StartTimer(formInt(r, "ticket_id"), formInt(r, "project_id"), ""); err != nil {
		_, msg := fail(err)
		flash(w, msg, true)
		redirectBack(w, r, "/time", "")
		return
	}
	redirectBack(w, r, "/time", "Timer started")
}

func (u *UI) timerStop(w http.ResponseWriter, r *http.Request) {
	e, err := u.db.StopTimer()
	if err != nil {
		redirectBack(w, r, "/time", "")
		return
	}
	redirectBack(w, r, "/time", "Logged "+fmtDur(e.DurationSec))
}

// DayGroup is one day of time entries.
type DayGroup struct {
	Date    string
	Label   string
	Total   int64
	GoalPct float64
	Entries []EntryRow
}
type EntryRow struct {
	store.TimeEntry
	Span  string
	Color string
	Dur   string
}
type TimeData struct {
	Base
	Open []store.Ticket
	Days []DayGroup
}

func (u *UI) timePage(w http.ResponseWriter, r *http.Request) {
	now := u.db.Now()
	from := now.AddDate(0, 0, -13).Format("2006-01-02")
	entries, err := u.db.ListEntries(from, "", 500)
	if err != nil {
		u.serverError(w, r, err)
		return
	}
	all, _ := u.db.ListTickets(store.TicketFilter{})
	projects, _ := u.db.ListProjects()
	colors := map[int64]string{}
	for _, p := range projects {
		colors[p.ID] = p.Color
	}
	d := TimeData{Base: u.base(w, r, "Time", "time")}
	for _, t := range all {
		if t.Status != "done" {
			d.Open = append(d.Open, t)
		}
	}
	goal := int64(u.db.FocusTargetMin()) * 60
	groups := map[string]*DayGroup{}
	var order []string
	for _, e := range entries {
		day := clip(e.StartedAt, 0, 10)
		g := groups[day]
		if g == nil {
			g = &DayGroup{Date: day, Label: mustTime(day).Format("Monday, Jan 2")}
			groups[day] = g
			order = append(order, day)
		}
		row := EntryRow{TimeEntry: e, Color: orDefault(colors[e.ProjectID], "var(--accent)"), Dur: fmtDur(e.DurationSec)}
		row.Span = clip(e.StartedAt, 11, 16) + " – " + orDefault(clip(e.EndedAt, 11, 16), "now")
		if e.Running {
			row.Dur = "running"
		} else {
			g.Total += e.DurationSec
		}
		g.Entries = append(g.Entries, row)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(order)))
	for _, day := range order {
		g := groups[day]
		g.GoalPct = pctOf(float64(g.Total), float64(goal))
		d.Days = append(d.Days, *g)
	}
	u.render(w, r, "time", 0, d)
}

type LogForm struct {
	Base
	Open       []store.Ticket
	From, To   string
	Note, Next string
	Error      string
	TicketID   int64
}

func (u *UI) logFormData(w http.ResponseWriter, r *http.Request) LogForm {
	all, _ := u.db.ListTickets(store.TicketFilter{})
	f := LogForm{Base: u.base(w, r, "Log time", "time"), Next: safeNext(r.URL.Query().Get("next"))}
	for _, t := range all {
		if t.Status != "done" {
			f.Open = append(f.Open, t)
		}
	}
	now := u.db.Now()
	f.To, f.From = now.Format("2006-01-02T15:04"), now.Add(-time.Hour).Format("2006-01-02T15:04")
	return f
}

func (u *UI) logForm(w http.ResponseWriter, r *http.Request) {
	f := u.logFormData(w, r)
	if len(f.Open) == 0 {
		flash(w, "There are no open tickets to log time against.", true)
		http.Redirect(w, r, "/time", http.StatusSeeOther)
		return
	}
	u.render(w, r, "logform", 0, f)
}

func (u *UI) logSave(w http.ResponseWriter, r *http.Request) {
	_, err := u.db.AddManualEntry(formInt(r, "ticket_id"), 0, r.FormValue("started_at"), r.FormValue("ended_at"), r.FormValue("note"))
	if err != nil {
		code, msg := fail(err)
		f := u.logFormData(w, r)
		f.From, f.To, f.Note, f.TicketID, f.Error, f.Next = r.FormValue("started_at"), r.FormValue("ended_at"), r.FormValue("note"), formInt(r, "ticket_id"), msg, r.FormValue("next")
		u.render(w, r, "logform", code, f)
		return
	}
	redirectBack(w, r, "/time", "Time logged")
}

func (u *UI) entryDelete(w http.ResponseWriter, r *http.Request) {
	if err := u.db.DeleteEntry(pathID(r)); err != nil {
		flash(w, "Could not delete the entry.", true)
	} else {
		flash(w, "Entry deleted", false)
	}
	redirectBack(w, r, "/time", "")
}

// ====================== palette + markdown preview ======================

type PaletteItem struct {
	Label, Sub, Icon, Hint string
	Href                   string // navigate
	Post                   string // or POST here
	Fields                 string // form-encoded POST fields
	Modal                  bool
	Keywords               string
}
type PaletteData struct{ Items []PaletteItem }

func (u *UI) palette(w http.ResponseWriter, r *http.Request) {
	items := []PaletteItem{
		{Label: "Go to Today", Icon: "today", Hint: "1", Href: "/today"}, {Label: "Go to Projects", Icon: "projects", Hint: "2", Href: "/projects"},
		{Label: "Go to Tickets", Icon: "tickets", Hint: "3", Href: "/tickets"}, {Label: "Go to Plan", Icon: "plan", Hint: "4", Href: "/plan"},
		{Label: "Go to Time", Icon: "time", Hint: "5", Href: "/time"}, {Label: "Go to Insights", Icon: "insights", Hint: "6", Href: "/insights"},
		{Label: "Open Explore (build a visual)", Icon: "insights", Href: "/insights/explore"},
		{Label: "New ticket", Icon: "plus", Hint: "n", Href: "/tickets/new", Modal: true}, {Label: "New project", Icon: "plus", Href: "/projects/new", Modal: true},
		{Label: "New planned block", Icon: "plus", Href: "/plan/new", Modal: true}, {Label: "Log time", Icon: "plus", Href: "/time/log", Modal: true},
		{Label: "Switch light / dark", Icon: "moon", Href: "#theme"},
	}
	if e, ok, _ := u.db.RunningTimer(); ok {
		items = append([]PaletteItem{{Label: "Stop timer (" + orDefault(e.TicketTitle, e.Project) + ")", Icon: "stop", Hint: "t", Post: "/timer/stop"}}, items...)
	}
	tickets, _ := u.db.ListTickets(store.TicketFilter{})
	for _, t := range tickets {
		if t.Status == "done" {
			continue
		}
		id := strconv.FormatInt(t.ID, 10)
		items = append(items,
			PaletteItem{Label: "Start timer: " + t.Title, Sub: t.Project, Icon: "play", Post: "/timer/start", Fields: url.Values{"ticket_id": {id}}.Encode(), Keywords: "start track timer"},
			PaletteItem{Label: "Open ticket: " + t.Title, Sub: t.Project, Icon: "edit", Href: "/tickets/" + id, Modal: true, Keywords: "edit"})
	}
	u.fragment(w, "palette", "fragment", PaletteData{items})
}

func (u *UI) mdPreview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	text := r.FormValue("text")
	if strings.TrimSpace(text) == "" {
		_, _ = w.Write([]byte(`<p class="muted">Nothing to preview yet.</p>`))
		return
	}
	_, _ = w.Write([]byte(md.Render(text)))
}
