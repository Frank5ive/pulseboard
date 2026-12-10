package store

import (
	"math/rand"
	"time"
)

// SeedDemo fills an empty database with ~90 days of plausible work history.
// It is a no-op when any project already exists. Deterministic for a given seed.
func (d *DB) SeedDemo(seed int64) error {
	var n int
	if err := d.QueryRow(`SELECT COUNT(*) FROM projects`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	rng := rand.New(rand.NewSource(seed))
	now := d.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())

	type pj struct{ name, key, color, desc string }
	pjs := []pj{
		{"Website Redesign", "WEB", "#4f8cff", "Marketing site and design system refresh"},
		{"Mobile App", "APP", "#22c55e", "Cross-platform companion app"},
		{"Data Pipeline", "DATA", "#f59e0b", "ETL and reporting infrastructure"},
		{"Internal Tools", "OPS", "#a855f7", "Automation and admin tooling"},
	}
	var ids []int64
	for _, p := range pjs {
		created, err := d.CreateProject(Project{Name: p.name, Key: p.key, Color: p.color, Description: p.desc})
		if err != nil {
			return err
		}
		ids = append(ids, created.ID)
	}

	verbs := []string{"Implement", "Fix", "Refactor", "Document", "Review", "Design", "Test", "Migrate", "Optimize", "Investigate"}
	nouns := []string{"login flow", "search index", "billing export", "dashboard cache", "onboarding wizard", "API rate limits",
		"image pipeline", "notification service", "role permissions", "report scheduler", "CSV importer", "audit log", "settings page", "webhook retries"}
	types := []string{"task", "task", "task", "bug", "feature", "chore"}

	// Performance improves slowly over time so trends/forecasts look real.
	for day := 90; day >= 0; day-- {
		date := today.AddDate(0, 0, -day)
		wd := date.Weekday()
		if wd == time.Saturday || wd == time.Sunday {
			continue
		}
		progress := float64(90-day) / 90.0
		nTickets := 1 + rng.Intn(3)
		for i := 0; i < nTickets; i++ {
			pid := ids[rng.Intn(len(ids))]
			est := []int{30, 60, 90, 120, 180, 240}[rng.Intn(6)]
			created := date.Add(time.Duration(8+rng.Intn(8))*time.Hour + time.Duration(rng.Intn(60))*time.Minute)
			due := created.AddDate(0, 0, 2+rng.Intn(6))
			t := Ticket{
				ProjectID: pid, Title: verbs[rng.Intn(len(verbs))] + " " + nouns[rng.Intn(len(nouns))],
				Type: types[rng.Intn(len(types))], Priority: 1 + rng.Intn(4), EstimateMin: est,
				DueAt: Fmt(due), CreatedAt: Fmt(created), Status: "todo",
			}
			// Older tickets are mostly finished; recent ones are still open.
			finishP := 0.55 + 0.4*progress
			if day > 6 && rng.Float64() < finishP+0.1 || day <= 6 && rng.Float64() < 0.3 {
				// Late rate shrinks as "performance" improves.
				lateP := 0.35 - 0.2*progress
				span := time.Duration(1+rng.Intn(5)) * 24 * time.Hour
				done := created.Add(span + time.Duration(rng.Intn(6))*time.Hour)
				if rng.Float64() < lateP {
					done = due.Add(time.Duration(1+rng.Intn(48)) * time.Hour)
				}
				if done.After(now) {
					done = now.Add(-time.Hour)
				}
				t.Status = "done"
				t.CompletedAt = Fmt(done)
				t.StartedAt = Fmt(created.Add(time.Duration(rng.Intn(20)) * time.Hour))
			} else if day < 14 && rng.Float64() < 0.4 {
				t.Status = []string{"in_progress", "review"}[rng.Intn(2)]
			}
			tk, err := d.CreateTicket(t)
			if err != nil {
				return err
			}
			if tk.Status == "done" || tk.Status == "in_progress" || tk.Status == "review" {
				// 70–130% of the estimate, split across 1–2 sessions.
				actual := int(float64(est) * (0.7 + 0.6*rng.Float64()))
				if actual < 10 {
					actual = 10
				}
				sessions := 1 + rng.Intn(2)
				start := created.Add(time.Duration(1+rng.Intn(24)) * time.Hour)
				for s := 0; s < sessions; s++ {
					mins := actual / sessions
					st := time.Date(start.Year(), start.Month(), start.Day(), 9+rng.Intn(8), rng.Intn(60), 0, 0, start.Location())
					if st.After(now.Add(-2 * time.Hour)) {
						st = now.Add(-time.Duration(mins+30) * time.Minute)
					}
					if _, err := d.AddManualEntry(tk.ID, 0, Fmt(st), Fmt(st.Add(time.Duration(mins)*time.Minute)), ""); err != nil {
						return err
					}
					start = start.AddDate(0, 0, 1)
				}
			}
		}
		// A recurring planning block and a couple of focus blocks per day.
		blocks := []struct {
			title, kind string
			hour, dur   int
		}{{"Daily planning", "meeting", 9, 30}, {"Deep work", "focus", 10, 120}}
		if rng.Float64() < 0.6 {
			blocks = append(blocks, struct {
				title, kind string
				hour, dur   int
			}{"Afternoon focus", "focus", 14, 90})
		}
		for _, b := range blocks {
			st := date.Add(time.Duration(b.hour) * time.Hour)
			en := st.Add(time.Duration(b.dur) * time.Minute)
			done := en.Before(now) && rng.Float64() < 0.65+0.3*progress
			if _, err := d.CreateEvent(Event{Title: b.title, Kind: b.kind, ProjectID: ids[rng.Intn(len(ids))],
				StartAt: Fmt(st), EndAt: Fmt(en), Done: done}); err != nil {
				return err
			}
		}
	}
	// A few upcoming events.
	for i := 1; i <= 4; i++ {
		st := today.AddDate(0, 0, i).Add(10 * time.Hour)
		if _, err := d.CreateEvent(Event{Title: "Deep work", Kind: "focus", ProjectID: ids[i%len(ids)],
			StartAt: Fmt(st), EndAt: Fmt(st.Add(2 * time.Hour))}); err != nil {
			return err
		}
	}
	return d.SetSetting("daily_focus_target_min", "240")
}
