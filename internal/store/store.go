// Package store owns the SQLite database: schema, analytics views and CRUD.
package store

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// TimeLayout is how every timestamp is stored (machine-local wall clock).
const TimeLayout = "2006-01-02 15:04:05"

// DB wraps *sql.DB.
type DB struct {
	*sql.DB
	Now func() time.Time // injectable clock for tests
}

// Open opens (and migrates) the database at path. Use ":memory:" for tests.
func Open(path string) (*DB, error) {
	dsn := path
	if path != ":memory:" {
		dsn = "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	} else {
		dsn = "file::memory:?_pragma=foreign_keys(1)"
	}
	sdb, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	sdb.SetMaxOpenConns(1) // single writer; the app is single-user
	db := &DB{DB: sdb, Now: time.Now}
	if _, err := sdb.Exec(schema); err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if _, err := sdb.Exec(views); err != nil {
		return nil, fmt.Errorf("views: %w", err)
	}
	return db, nil
}

// Fmt formats t in the storage layout.
func Fmt(t time.Time) string { return t.Format(TimeLayout) }

// ParseTime accepts the storage layout plus the layouts browsers send.
func ParseTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	for _, l := range []string{TimeLayout, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(l, s, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid time %q", s)
}

// NormTime converts user input to the storage layout ("" stays "").
func NormTime(s string) (string, error) {
	if strings.TrimSpace(s) == "" {
		return "", nil
	}
	t, err := ParseTime(s)
	if err != nil {
		return "", err
	}
	return Fmt(t), nil
}

func nz(s string) any {
	if s == "" {
		return nil
	}
	return s
}

const schema = `
CREATE TABLE IF NOT EXISTS projects (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL,
  key TEXT NOT NULL DEFAULT '',
  description TEXT NOT NULL DEFAULT '',
  color TEXT NOT NULL DEFAULT '#4f8cff',
  status TEXT NOT NULL DEFAULT 'active',
  created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS tickets (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  title TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  type TEXT NOT NULL DEFAULT 'task',
  priority INTEGER NOT NULL DEFAULT 2,
  status TEXT NOT NULL DEFAULT 'todo',
  estimate_min INTEGER NOT NULL DEFAULT 0,
  due_at TEXT,
  created_at TEXT NOT NULL,
  started_at TEXT,
  completed_at TEXT,
  tags TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_tickets_project ON tickets(project_id);
CREATE INDEX IF NOT EXISTS idx_tickets_status ON tickets(status);
CREATE TABLE IF NOT EXISTS time_entries (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  ticket_id INTEGER REFERENCES tickets(id) ON DELETE CASCADE,
  project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  started_at TEXT NOT NULL,
  ended_at TEXT,
  duration_sec INTEGER NOT NULL DEFAULT 0,
  note TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_time_ticket ON time_entries(ticket_id);
CREATE INDEX IF NOT EXISTS idx_time_started ON time_entries(started_at);
CREATE TABLE IF NOT EXISTS events (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  title TEXT NOT NULL,
  kind TEXT NOT NULL DEFAULT 'focus',
  project_id INTEGER REFERENCES projects(id) ON DELETE SET NULL,
  ticket_id INTEGER REFERENCES tickets(id) ON DELETE SET NULL,
  start_at TEXT NOT NULL,
  end_at TEXT NOT NULL,
  done INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_events_start ON events(start_at);
CREATE TABLE IF NOT EXISTS dashboards (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL,
  spec TEXT NOT NULL DEFAULT '{}',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS settings (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
`

// Analytics datasets are plain SQL views; the analytics package whitelists
// their columns, so nothing user-supplied is ever interpolated into SQL.
const views = `
DROP VIEW IF EXISTS v_tickets;
CREATE VIEW v_tickets AS
SELECT
  t.id AS ticket_id,
  t.title AS title,
  p.name AS project,
  t.type AS type,
  CASE t.priority WHEN 4 THEN 'Critical' WHEN 3 THEN 'High' WHEN 2 THEN 'Medium' ELSE 'Low' END AS priority,
  CASE t.status WHEN 'todo' THEN 'To do' WHEN 'in_progress' THEN 'In progress' WHEN 'review' THEN 'Review' ELSE 'Done' END AS status,
  t.created_at AS created_at,
  t.completed_at AS completed_at,
  t.due_at AS due_at,
  1 AS tickets,
  CASE WHEN t.status='done' THEN 1 ELSE 0 END AS is_done,
  CASE WHEN t.status!='done' AND t.due_at IS NOT NULL AND t.due_at < datetime('now','localtime') THEN 1 ELSE 0 END AS is_overdue,
  CASE WHEN t.status='done' AND t.due_at IS NOT NULL THEN 1 ELSE 0 END AS has_due_done,
  CASE WHEN t.status='done' AND t.due_at IS NOT NULL AND t.completed_at <= t.due_at THEN 1 ELSE 0 END AS on_time,
  t.estimate_min/60.0 AS estimate_hours,
  COALESCE((SELECT SUM(e.duration_sec) FROM time_entries e WHERE e.ticket_id=t.id AND e.ended_at IS NOT NULL),0)/3600.0 AS actual_hours,
  CASE WHEN t.status='done' AND t.completed_at IS NOT NULL THEN (julianday(t.completed_at)-julianday(t.created_at))*24.0 END AS lead_time_hours,
  CASE WHEN t.status='done' AND t.started_at IS NOT NULL AND t.completed_at IS NOT NULL THEN (julianday(t.completed_at)-julianday(t.started_at))*24.0 END AS cycle_time_hours,
  CASE WHEN t.status='done' AND t.estimate_min>0 THEN
    t.estimate_min/60.0 END AS done_estimate_hours,
  CASE WHEN t.status='done' AND t.estimate_min>0 THEN
    COALESCE((SELECT SUM(e.duration_sec) FROM time_entries e WHERE e.ticket_id=t.id AND e.ended_at IS NOT NULL),0)/3600.0 END AS done_actual_hours
FROM tickets t JOIN projects p ON p.id=t.project_id;

DROP VIEW IF EXISTS v_time;
CREATE VIEW v_time AS
SELECT
  e.id AS entry_id,
  p.name AS project,
  COALESCE(t.title,'(no ticket)') AS ticket,
  COALESCE(t.type,'none') AS type,
  e.started_at AS started_at,
  1 AS sessions,
  e.duration_sec/3600.0 AS hours,
  e.duration_sec/60.0 AS minutes
FROM time_entries e
JOIN projects p ON p.id=e.project_id
LEFT JOIN tickets t ON t.id=e.ticket_id
WHERE e.ended_at IS NOT NULL;

DROP VIEW IF EXISTS v_schedule;
CREATE VIEW v_schedule AS
SELECT
  s.id AS event_id,
  s.title AS title,
  CASE s.kind WHEN 'focus' THEN 'Focus' WHEN 'meeting' THEN 'Meeting' WHEN 'deadline' THEN 'Deadline' ELSE 'Other' END AS kind,
  COALESCE(p.name,'(none)') AS project,
  s.start_at AS start_at,
  1 AS events,
  s.done AS completed,
  CASE WHEN s.done=0 AND s.end_at < datetime('now','localtime') THEN 1 ELSE 0 END AS missed,
  (julianday(s.end_at)-julianday(s.start_at))*24.0 AS planned_hours
FROM events s LEFT JOIN projects p ON p.id=s.project_id;
`
