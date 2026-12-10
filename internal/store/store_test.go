package store

import (
	"errors"
	"testing"
	"time"
)

func newDB(t *testing.T) (*DB, *time.Time) {
	t.Helper()
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	clock := time.Date(2026, 3, 10, 9, 0, 0, 0, time.Local)
	db.Now = func() time.Time { return clock }
	return db, &clock
}

func TestTicketStatusLifecycle(t *testing.T) {
	db, clock := newDB(t)
	p, err := db.CreateProject(Project{Name: "Alpha"})
	if err != nil {
		t.Fatal(err)
	}
	tk, err := db.CreateTicket(Ticket{ProjectID: p.ID, Title: "Write docs", EstimateMin: 60})
	if err != nil {
		t.Fatal(err)
	}
	if tk.Status != "todo" || tk.StartedAt != "" || tk.CompletedAt != "" {
		t.Fatalf("new ticket should be untouched: %+v", tk)
	}
	*clock = clock.Add(time.Hour)
	tk, _ = db.SetTicketStatus(tk.ID, "in_progress")
	if tk.StartedAt == "" || tk.CompletedAt != "" {
		t.Fatalf("in_progress should set started_at only: %+v", tk)
	}
	*clock = clock.Add(time.Hour)
	tk, _ = db.SetTicketStatus(tk.ID, "done")
	if tk.CompletedAt != Fmt(*clock) {
		t.Fatalf("done should stamp completed_at, got %q", tk.CompletedAt)
	}
	tk, _ = db.SetTicketStatus(tk.ID, "todo")
	if tk.CompletedAt != "" {
		t.Fatalf("reopening must clear completed_at, got %q", tk.CompletedAt)
	}
}

func TestValidation(t *testing.T) {
	db, _ := newDB(t)
	if _, err := db.CreateProject(Project{Name: "  "}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("blank project name: %v", err)
	}
	p, _ := db.CreateProject(Project{Name: "P"})
	for name, tk := range map[string]Ticket{
		"no title":     {ProjectID: p.ID},
		"bad status":   {ProjectID: p.ID, Title: "x", Status: "nope"},
		"bad type":     {ProjectID: p.ID, Title: "x", Type: "epic"},
		"bad due":      {ProjectID: p.ID, Title: "x", DueAt: "tomorrow-ish"},
		"bad prio":     {ProjectID: p.ID, Title: "x", Priority: 9},
		"no project":   {Title: "x"},
		"neg estimate": {ProjectID: p.ID, Title: "x", EstimateMin: -5},
	} {
		if _, err := db.CreateTicket(tk); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: want ErrInvalid, got %v", name, err)
		}
	}
	if _, err := db.GetTicket(999); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing ticket: %v", err)
	}
}

func TestTimerFlow(t *testing.T) {
	db, clock := newDB(t)
	p, _ := db.CreateProject(Project{Name: "P"})
	a, _ := db.CreateTicket(Ticket{ProjectID: p.ID, Title: "A"})
	b, _ := db.CreateTicket(Ticket{ProjectID: p.ID, Title: "B"})

	if _, err := db.StopTimer(); !errors.Is(err, ErrNotFound) {
		t.Fatalf("stop with nothing running: %v", err)
	}
	if _, err := db.StartTimer(a.ID, 0, ""); err != nil {
		t.Fatal(err)
	}
	got, _ := db.GetTicket(a.ID)
	if got.Status != "in_progress" {
		t.Fatalf("starting a timer should move todo → in_progress, got %s", got.Status)
	}
	*clock = clock.Add(30 * time.Minute)
	// Starting another timer implicitly stops the first and logs 30 min.
	if _, err := db.StartTimer(b.ID, 0, ""); err != nil {
		t.Fatal(err)
	}
	a, _ = db.GetTicket(a.ID)
	if a.SpentSec != 1800 {
		t.Fatalf("ticket A spent = %d, want 1800", a.SpentSec)
	}
	*clock = clock.Add(10 * time.Minute)
	e, ok, _ := db.RunningTimer()
	if !ok || e.TicketID != b.ID || e.DurationSec != 600 {
		t.Fatalf("running timer wrong: %+v ok=%v", e, ok)
	}
	stopped, err := db.StopTimer()
	if err != nil || stopped.DurationSec != 600 {
		t.Fatalf("stop: %+v %v", stopped, err)
	}
	if _, ok, _ := db.RunningTimer(); ok {
		t.Fatal("timer should be stopped")
	}
}

func TestManualEntryValidation(t *testing.T) {
	db, _ := newDB(t)
	p, _ := db.CreateProject(Project{Name: "P"})
	if _, err := db.AddManualEntry(0, p.ID, "2026-03-10 10:00:00", "2026-03-10 09:00:00", ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("end before start: %v", err)
	}
	e, err := db.AddManualEntry(0, p.ID, "2026-03-10T09:00", "2026-03-10T10:30", "x")
	if err != nil || e.DurationSec != 5400 {
		t.Fatalf("manual entry: %+v %v", e, err)
	}
}

func TestSeedIdempotent(t *testing.T) {
	db, _ := newDB(t)
	db.Now = time.Now
	if err := db.SeedDemo(1); err != nil {
		t.Fatal(err)
	}
	var n1, n2 int
	db.QueryRow(`SELECT COUNT(*) FROM tickets`).Scan(&n1)
	if n1 < 50 {
		t.Fatalf("expected a meaningful demo set, got %d tickets", n1)
	}
	if err := db.SeedDemo(1); err != nil {
		t.Fatal(err)
	}
	db.QueryRow(`SELECT COUNT(*) FROM tickets`).Scan(&n2)
	if n1 != n2 {
		t.Fatalf("seeding twice changed data: %d vs %d", n1, n2)
	}
}

func TestDeleteProjectCascades(t *testing.T) {
	db, _ := newDB(t)
	p, _ := db.CreateProject(Project{Name: "P"})
	tk, _ := db.CreateTicket(Ticket{ProjectID: p.ID, Title: "x"})
	db.AddManualEntry(tk.ID, 0, "2026-03-10 09:00:00", "2026-03-10 10:00:00", "")
	if err := db.DeleteProject(p.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	db.QueryRow(`SELECT (SELECT COUNT(*) FROM tickets)+(SELECT COUNT(*) FROM time_entries)`).Scan(&n)
	if n != 0 {
		t.Fatalf("cascade left %d rows", n)
	}
}
