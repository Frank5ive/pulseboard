package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("not found")

// ErrInvalid marks a validation failure (maps to HTTP 400).
var ErrInvalid = errors.New("invalid input")

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// ---------- Projects ----------

type Project struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Key         string `json:"key"`
	Description string `json:"description"`
	Color       string `json:"color"`
	Status      string `json:"status"`
	CreatedAt   string `json:"created_at"`
	Open        int    `json:"open_tickets"`
	Done        int    `json:"done_tickets"`
	SpentSec    int64  `json:"spent_sec"`
}

var projectStatuses = map[string]bool{"active": true, "paused": true, "archived": true}

func (d *DB) ListProjects() ([]Project, error) {
	rows, err := d.Query(`
SELECT p.id,p.name,p.key,p.description,p.color,p.status,p.created_at,
 (SELECT COUNT(*) FROM tickets t WHERE t.project_id=p.id AND t.status!='done'),
 (SELECT COUNT(*) FROM tickets t WHERE t.project_id=p.id AND t.status='done'),
 COALESCE((SELECT SUM(duration_sec) FROM time_entries e WHERE e.project_id=p.id AND e.ended_at IS NOT NULL),0)
FROM projects p ORDER BY p.status='archived', p.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Project{}
	for rows.Next() {
		var p Project
		if err := rows.Scan(&p.ID, &p.Name, &p.Key, &p.Description, &p.Color, &p.Status, &p.CreatedAt, &p.Open, &p.Done, &p.SpentSec); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (d *DB) validateProject(p *Project) error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return invalid("project name is required")
	}
	if p.Status == "" {
		p.Status = "active"
	}
	if !projectStatuses[p.Status] {
		return invalid("unknown project status %q", p.Status)
	}
	if p.Color == "" {
		p.Color = "#4f8cff"
	}
	if p.Key == "" {
		p.Key = strings.ToUpper(strings.ReplaceAll(p.Name, " ", ""))
		if len(p.Key) > 4 {
			p.Key = p.Key[:4]
		}
	}
	return nil
}

func (d *DB) CreateProject(p Project) (Project, error) {
	if err := d.validateProject(&p); err != nil {
		return p, err
	}
	p.CreatedAt = Fmt(d.Now())
	res, err := d.Exec(`INSERT INTO projects(name,key,description,color,status,created_at) VALUES(?,?,?,?,?,?)`,
		p.Name, p.Key, p.Description, p.Color, p.Status, p.CreatedAt)
	if err != nil {
		return p, err
	}
	p.ID, _ = res.LastInsertId()
	return p, nil
}

func (d *DB) UpdateProject(id int64, p Project) (Project, error) {
	if err := d.validateProject(&p); err != nil {
		return p, err
	}
	res, err := d.Exec(`UPDATE projects SET name=?,key=?,description=?,color=?,status=? WHERE id=?`,
		p.Name, p.Key, p.Description, p.Color, p.Status, id)
	if err != nil {
		return p, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return p, ErrNotFound
	}
	p.ID = id
	return p, nil
}

func (d *DB) DeleteProject(id int64) error { return d.deleteByID("projects", id) }

func (d *DB) deleteByID(table string, id int64) error {
	res, err := d.Exec("DELETE FROM "+table+" WHERE id=?", id) // table is a package-internal constant
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ---------- Tickets ----------

type Ticket struct {
	ID          int64  `json:"id"`
	ProjectID   int64  `json:"project_id"`
	Project     string `json:"project"`
	Color       string `json:"color"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Type        string `json:"type"`
	Priority    int    `json:"priority"`
	Status      string `json:"status"`
	EstimateMin int    `json:"estimate_min"`
	DueAt       string `json:"due_at"`
	CreatedAt   string `json:"created_at"`
	StartedAt   string `json:"started_at"`
	CompletedAt string `json:"completed_at"`
	Tags        string `json:"tags"`
	SpentSec    int64  `json:"spent_sec"`
}

var (
	ticketStatuses = map[string]bool{"todo": true, "in_progress": true, "review": true, "done": true}
	ticketTypes    = map[string]bool{"task": true, "bug": true, "feature": true, "chore": true}
)

const ticketSelect = `
SELECT t.id,t.project_id,p.name,p.color,t.title,t.description,t.type,t.priority,t.status,t.estimate_min,
 COALESCE(t.due_at,''),t.created_at,COALESCE(t.started_at,''),COALESCE(t.completed_at,''),t.tags,
 COALESCE((SELECT SUM(e.duration_sec) FROM time_entries e WHERE e.ticket_id=t.id AND e.ended_at IS NOT NULL),0)
FROM tickets t JOIN projects p ON p.id=t.project_id`

func scanTicket(r interface{ Scan(...any) error }) (Ticket, error) {
	var t Ticket
	err := r.Scan(&t.ID, &t.ProjectID, &t.Project, &t.Color, &t.Title, &t.Description, &t.Type, &t.Priority, &t.Status,
		&t.EstimateMin, &t.DueAt, &t.CreatedAt, &t.StartedAt, &t.CompletedAt, &t.Tags, &t.SpentSec)
	return t, err
}

// TicketFilter narrows ListTickets.
type TicketFilter struct {
	ProjectID int64
	Status    string
	Query     string
}

func (d *DB) ListTickets(f TicketFilter) ([]Ticket, error) {
	q := ticketSelect + " WHERE 1=1"
	var args []any
	if f.ProjectID > 0 {
		q += " AND t.project_id=?"
		args = append(args, f.ProjectID)
	}
	if f.Status != "" {
		q += " AND t.status=?"
		args = append(args, f.Status)
	}
	if f.Query != "" {
		q += " AND (t.title LIKE ? OR t.tags LIKE ?)"
		like := "%" + f.Query + "%"
		args = append(args, like, like)
	}
	q += " ORDER BY t.status='done', t.priority DESC, COALESCE(t.due_at,'9999'), t.id DESC"
	rows, err := d.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Ticket{}
	for rows.Next() {
		t, err := scanTicket(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (d *DB) GetTicket(id int64) (Ticket, error) {
	t, err := scanTicket(d.QueryRow(ticketSelect+" WHERE t.id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNotFound
	}
	return t, err
}

func (d *DB) normTicket(t *Ticket) error {
	t.Title = strings.TrimSpace(t.Title)
	if t.Title == "" {
		return invalid("ticket title is required")
	}
	if t.ProjectID == 0 {
		return invalid("project_id is required")
	}
	if t.Type == "" {
		t.Type = "task"
	}
	if !ticketTypes[t.Type] {
		return invalid("unknown ticket type %q", t.Type)
	}
	if t.Status == "" {
		t.Status = "todo"
	}
	if !ticketStatuses[t.Status] {
		return invalid("unknown ticket status %q", t.Status)
	}
	if t.Priority == 0 {
		t.Priority = 2
	}
	if t.Priority < 1 || t.Priority > 4 {
		return invalid("priority must be 1..4")
	}
	if t.EstimateMin < 0 {
		return invalid("estimate must be >= 0")
	}
	var err error
	if t.DueAt, err = NormTime(t.DueAt); err != nil {
		return invalid("due_at: %v", err)
	}
	return nil
}

// applyStatus keeps started_at/completed_at consistent with status.
func (d *DB) applyStatus(t *Ticket, prev string) {
	now := Fmt(d.Now())
	switch t.Status {
	case "todo":
		if prev == "" || prev == "done" {
			t.CompletedAt = ""
		}
	case "in_progress", "review":
		if t.StartedAt == "" {
			t.StartedAt = now
		}
		t.CompletedAt = ""
	case "done":
		if t.CompletedAt == "" {
			t.CompletedAt = now
		}
		if t.StartedAt == "" {
			t.StartedAt = t.CompletedAt
		}
	}
}

func (d *DB) CreateTicket(t Ticket) (Ticket, error) {
	if err := d.normTicket(&t); err != nil {
		return t, err
	}
	if t.CreatedAt == "" {
		t.CreatedAt = Fmt(d.Now())
	}
	d.applyStatus(&t, "")
	res, err := d.Exec(`INSERT INTO tickets(project_id,title,description,type,priority,status,estimate_min,due_at,created_at,started_at,completed_at,tags)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, t.ProjectID, t.Title, t.Description, t.Type, t.Priority, t.Status, t.EstimateMin,
		nz(t.DueAt), t.CreatedAt, nz(t.StartedAt), nz(t.CompletedAt), t.Tags)
	if err != nil {
		return t, err
	}
	id, _ := res.LastInsertId()
	return d.GetTicket(id)
}

func (d *DB) UpdateTicket(id int64, in Ticket) (Ticket, error) {
	cur, err := d.GetTicket(id)
	if err != nil {
		return in, err
	}
	in.StartedAt, in.CompletedAt, in.CreatedAt = cur.StartedAt, cur.CompletedAt, cur.CreatedAt
	if err := d.normTicket(&in); err != nil {
		return in, err
	}
	d.applyStatus(&in, cur.Status)
	_, err = d.Exec(`UPDATE tickets SET project_id=?,title=?,description=?,type=?,priority=?,status=?,estimate_min=?,due_at=?,started_at=?,completed_at=?,tags=? WHERE id=?`,
		in.ProjectID, in.Title, in.Description, in.Type, in.Priority, in.Status, in.EstimateMin, nz(in.DueAt),
		nz(in.StartedAt), nz(in.CompletedAt), in.Tags, id)
	if err != nil {
		return in, err
	}
	return d.GetTicket(id)
}

// SetTicketStatus is the kanban drag-and-drop fast path.
func (d *DB) SetTicketStatus(id int64, status string) (Ticket, error) {
	cur, err := d.GetTicket(id)
	if err != nil {
		return cur, err
	}
	cur.Status = status
	return d.UpdateTicket(id, cur)
}

func (d *DB) DeleteTicket(id int64) error { return d.deleteByID("tickets", id) }

// ---------- Time tracking ----------

type TimeEntry struct {
	ID          int64  `json:"id"`
	TicketID    int64  `json:"ticket_id"`
	TicketTitle string `json:"ticket_title"`
	ProjectID   int64  `json:"project_id"`
	Project     string `json:"project"`
	StartedAt   string `json:"started_at"`
	EndedAt     string `json:"ended_at"`
	DurationSec int64  `json:"duration_sec"`
	Note        string `json:"note"`
	Running     bool   `json:"running"`
}

const entrySelect = `
SELECT e.id,COALESCE(e.ticket_id,0),COALESCE(t.title,''),e.project_id,p.name,e.started_at,COALESCE(e.ended_at,''),e.duration_sec,e.note
FROM time_entries e JOIN projects p ON p.id=e.project_id LEFT JOIN tickets t ON t.id=e.ticket_id`

func scanEntry(r interface{ Scan(...any) error }) (TimeEntry, error) {
	var e TimeEntry
	err := r.Scan(&e.ID, &e.TicketID, &e.TicketTitle, &e.ProjectID, &e.Project, &e.StartedAt, &e.EndedAt, &e.DurationSec, &e.Note)
	e.Running = e.EndedAt == ""
	return e, err
}

// RunningTimer returns the active entry, or ok=false.
func (d *DB) RunningTimer() (TimeEntry, bool, error) {
	e, err := scanEntry(d.QueryRow(entrySelect + " WHERE e.ended_at IS NULL ORDER BY e.id DESC LIMIT 1"))
	if errors.Is(err, sql.ErrNoRows) {
		return e, false, nil
	}
	if err != nil {
		return e, false, err
	}
	if st, perr := ParseTime(e.StartedAt); perr == nil {
		e.DurationSec = int64(d.Now().Sub(st).Seconds())
	}
	return e, true, nil
}

// StartTimer stops any running timer then starts a new one on the ticket
// (or directly on a project when ticketID is 0).
func (d *DB) StartTimer(ticketID, projectID int64, note string) (TimeEntry, error) {
	if _, _, err := d.stopTimer(); err != nil {
		return TimeEntry{}, err
	}
	if ticketID > 0 {
		t, err := d.GetTicket(ticketID)
		if err != nil {
			return TimeEntry{}, err
		}
		projectID = t.ProjectID
		if t.Status == "todo" {
			if _, err := d.SetTicketStatus(ticketID, "in_progress"); err != nil {
				return TimeEntry{}, err
			}
		}
	}
	if projectID == 0 {
		return TimeEntry{}, invalid("ticket_id or project_id is required")
	}
	res, err := d.Exec(`INSERT INTO time_entries(ticket_id,project_id,started_at,note) VALUES(?,?,?,?)`,
		sql.NullInt64{Int64: ticketID, Valid: ticketID > 0}, projectID, Fmt(d.Now()), note)
	if err != nil {
		return TimeEntry{}, err
	}
	id, _ := res.LastInsertId()
	e, err := scanEntry(d.QueryRow(entrySelect+" WHERE e.id=?", id))
	return e, err
}

func (d *DB) stopTimer() (TimeEntry, bool, error) {
	e, ok, err := d.RunningTimer()
	if err != nil || !ok {
		return e, false, err
	}
	end := d.Now()
	st, _ := ParseTime(e.StartedAt)
	dur := int64(end.Sub(st).Seconds())
	if dur < 0 {
		dur = 0
	}
	if _, err := d.Exec(`UPDATE time_entries SET ended_at=?,duration_sec=? WHERE id=?`, Fmt(end), dur, e.ID); err != nil {
		return e, false, err
	}
	e.EndedAt, e.DurationSec, e.Running = Fmt(end), dur, false
	return e, true, nil
}

// StopTimer ends the running timer; ErrNotFound when none is running.
func (d *DB) StopTimer() (TimeEntry, error) {
	e, ok, err := d.stopTimer()
	if err != nil {
		return e, err
	}
	if !ok {
		return e, ErrNotFound
	}
	return e, nil
}

// AddManualEntry records time after the fact.
func (d *DB) AddManualEntry(ticketID, projectID int64, start, end, note string) (TimeEntry, error) {
	s, err := ParseTime(start)
	if err != nil {
		return TimeEntry{}, invalid("started_at: %v", err)
	}
	e, err := ParseTime(end)
	if err != nil {
		return TimeEntry{}, invalid("ended_at: %v", err)
	}
	if !e.After(s) {
		return TimeEntry{}, invalid("ended_at must be after started_at")
	}
	if ticketID > 0 {
		t, err := d.GetTicket(ticketID)
		if err != nil {
			return TimeEntry{}, err
		}
		projectID = t.ProjectID
	}
	if projectID == 0 {
		return TimeEntry{}, invalid("ticket_id or project_id is required")
	}
	res, err := d.Exec(`INSERT INTO time_entries(ticket_id,project_id,started_at,ended_at,duration_sec,note) VALUES(?,?,?,?,?,?)`,
		sql.NullInt64{Int64: ticketID, Valid: ticketID > 0}, projectID, Fmt(s), Fmt(e), int64(e.Sub(s).Seconds()), note)
	if err != nil {
		return TimeEntry{}, err
	}
	id, _ := res.LastInsertId()
	return scanEntry(d.QueryRow(entrySelect+" WHERE e.id=?", id))
}

// ListEntries returns finished and running entries starting in [from, to].
func (d *DB) ListEntries(from, to string, limit int) ([]TimeEntry, error) {
	q := entrySelect + " WHERE 1=1"
	var args []any
	if from != "" {
		q += " AND e.started_at >= ?"
		args = append(args, from)
	}
	if to != "" {
		q += " AND e.started_at < ?"
		args = append(args, to)
	}
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	q += " ORDER BY e.started_at DESC LIMIT " + strconv.Itoa(limit)
	rows, err := d.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TimeEntry{}
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (d *DB) DeleteEntry(id int64) error { return d.deleteByID("time_entries", id) }

// ---------- Schedule ----------

type Event struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	Kind      string `json:"kind"`
	ProjectID int64  `json:"project_id"`
	TicketID  int64  `json:"ticket_id"`
	Project   string `json:"project"`
	Color     string `json:"color"`
	StartAt   string `json:"start_at"`
	EndAt     string `json:"end_at"`
	Done      bool   `json:"done"`
}

var eventKinds = map[string]bool{"focus": true, "meeting": true, "deadline": true, "other": true}

const eventSelect = `
SELECT s.id,s.title,s.kind,COALESCE(s.project_id,0),COALESCE(s.ticket_id,0),COALESCE(p.name,''),COALESCE(p.color,'#8892a6'),s.start_at,s.end_at,s.done
FROM events s LEFT JOIN projects p ON p.id=s.project_id`

func scanEvent(r interface{ Scan(...any) error }) (Event, error) {
	var e Event
	var done int
	err := r.Scan(&e.ID, &e.Title, &e.Kind, &e.ProjectID, &e.TicketID, &e.Project, &e.Color, &e.StartAt, &e.EndAt, &done)
	e.Done = done != 0
	return e, err
}

func (d *DB) ListEvents(from, to string) ([]Event, error) {
	q := eventSelect + " WHERE 1=1"
	var args []any
	if from != "" {
		q += " AND s.end_at >= ?"
		args = append(args, from)
	}
	if to != "" {
		q += " AND s.start_at < ?"
		args = append(args, to)
	}
	q += " ORDER BY s.start_at"
	rows, err := d.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (d *DB) normEvent(e *Event) error {
	e.Title = strings.TrimSpace(e.Title)
	if e.Title == "" {
		return invalid("event title is required")
	}
	if e.Kind == "" {
		e.Kind = "focus"
	}
	if !eventKinds[e.Kind] {
		return invalid("unknown event kind %q", e.Kind)
	}
	s, err := ParseTime(e.StartAt)
	if err != nil {
		return invalid("start_at: %v", err)
	}
	en := s.Add(time.Hour)
	if e.EndAt != "" {
		if en, err = ParseTime(e.EndAt); err != nil {
			return invalid("end_at: %v", err)
		}
	}
	if en.Before(s) {
		return invalid("end_at must not be before start_at")
	}
	e.StartAt, e.EndAt = Fmt(s), Fmt(en)
	return nil
}

func (d *DB) CreateEvent(e Event) (Event, error) {
	if err := d.normEvent(&e); err != nil {
		return e, err
	}
	res, err := d.Exec(`INSERT INTO events(title,kind,project_id,ticket_id,start_at,end_at,done) VALUES(?,?,?,?,?,?,?)`,
		e.Title, e.Kind, sql.NullInt64{Int64: e.ProjectID, Valid: e.ProjectID > 0},
		sql.NullInt64{Int64: e.TicketID, Valid: e.TicketID > 0}, e.StartAt, e.EndAt, b2i(e.Done))
	if err != nil {
		return e, err
	}
	id, _ := res.LastInsertId()
	return scanEvent(d.QueryRow(eventSelect+" WHERE s.id=?", id))
}

func (d *DB) UpdateEvent(id int64, e Event) (Event, error) {
	if err := d.normEvent(&e); err != nil {
		return e, err
	}
	res, err := d.Exec(`UPDATE events SET title=?,kind=?,project_id=?,ticket_id=?,start_at=?,end_at=?,done=? WHERE id=?`,
		e.Title, e.Kind, sql.NullInt64{Int64: e.ProjectID, Valid: e.ProjectID > 0},
		sql.NullInt64{Int64: e.TicketID, Valid: e.TicketID > 0}, e.StartAt, e.EndAt, b2i(e.Done), id)
	if err != nil {
		return e, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return e, ErrNotFound
	}
	return scanEvent(d.QueryRow(eventSelect+" WHERE s.id=?", id))
}

func (d *DB) DeleteEvent(id int64) error { return d.deleteByID("events", id) }

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ---------- Dashboards ----------

type Dashboard struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Spec      string `json:"spec"` // opaque JSON owned by the UI
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

func (d *DB) ListDashboards() ([]Dashboard, error) {
	rows, err := d.Query(`SELECT id,name,spec,created_at,updated_at FROM dashboards ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Dashboard{}
	for rows.Next() {
		var x Dashboard
		if err := rows.Scan(&x.ID, &x.Name, &x.Spec, &x.CreatedAt, &x.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (d *DB) SaveDashboard(id int64, x Dashboard) (Dashboard, error) {
	x.Name = strings.TrimSpace(x.Name)
	if x.Name == "" {
		return x, invalid("dashboard name is required")
	}
	if x.Spec == "" {
		x.Spec = "{}"
	}
	now := Fmt(d.Now())
	if id == 0 {
		res, err := d.Exec(`INSERT INTO dashboards(name,spec,created_at,updated_at) VALUES(?,?,?,?)`, x.Name, x.Spec, now, now)
		if err != nil {
			return x, err
		}
		x.ID, _ = res.LastInsertId()
		x.CreatedAt, x.UpdatedAt = now, now
		return x, nil
	}
	res, err := d.Exec(`UPDATE dashboards SET name=?,spec=?,updated_at=? WHERE id=?`, x.Name, x.Spec, now, id)
	if err != nil {
		return x, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return x, ErrNotFound
	}
	x.ID, x.UpdatedAt = id, now
	return x, nil
}

func (d *DB) DeleteDashboard(id int64) error { return d.deleteByID("dashboards", id) }

// ---------- Settings ----------

func (d *DB) Setting(key, def string) string {
	var v string
	if err := d.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&v); err != nil {
		return def
	}
	return v
}

func (d *DB) SetSetting(key, val string) error {
	_, err := d.Exec(`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, val)
	return err
}

// FocusTargetMin is the daily focus goal in minutes (default 240).
func (d *DB) FocusTargetMin() int {
	n, err := strconv.Atoi(d.Setting("daily_focus_target_min", "240"))
	if err != nil || n <= 0 {
		return 240
	}
	return n
}
