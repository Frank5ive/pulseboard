package analytics

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"time"
)

const dayLayout = "2006-01-02"

// Component is one weighted part of the performance score.
type Component struct {
	Key       string  `json:"key"`
	Label     string  `json:"label"`
	Score     float64 `json:"score"` // 0..100
	Weight    float64 `json:"weight"`
	Value     string  `json:"value"`
	Detail    string  `json:"detail"`
	Available bool    `json:"available"`
}

// DayPoint is one day on the activity sparkline.
type DayPoint struct {
	Date       string  `json:"date"`
	FocusHours float64 `json:"focus_hours"`
	Completed  int     `json:"completed"`
}

// Performance is the dashboard "how am I doing" payload.
type Performance struct {
	From          string      `json:"from"`
	To            string      `json:"to"`
	Score         float64     `json:"score"`
	PrevScore     float64     `json:"prev_score"`
	Delta         float64     `json:"delta"`
	Grade         string      `json:"grade"`
	Components    []Component `json:"components"`
	Completed     int         `json:"completed"`
	CompletedPrev int         `json:"completed_prev"`
	FocusHours    float64     `json:"focus_hours"`
	FocusTarget   float64     `json:"focus_target_hours"`
	OpenTickets   int         `json:"open_tickets"`
	Overdue       int         `json:"overdue"`
	StreakDays    int         `json:"streak_days"`
	Daily         []DayPoint  `json:"daily"`
	Summary       []string    `json:"summary"`
}

type counts struct {
	completed, withDue, onTime int
	accuracy                   sql.NullFloat64
	focusHours                 float64
	focusTarget                float64
	events, eventsDone         int
}

func weekdays(from, to time.Time) int {
	n := 0
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		if d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
			n++
		}
	}
	return n
}

func gather(ctx context.Context, db *sql.DB, from, to, today time.Time, targetMin int) (counts, error) {
	var c counts
	f, t := from.Format(dayLayout), to.Format(dayLayout)
	err := db.QueryRowContext(ctx, `
SELECT COUNT(*), COALESCE(SUM(CASE WHEN due_at IS NOT NULL THEN 1 ELSE 0 END),0),
       COALESCE(SUM(CASE WHEN due_at IS NOT NULL AND completed_at<=due_at THEN 1 ELSE 0 END),0)
FROM tickets WHERE status='done' AND completed_at>=? AND completed_at<date(?,'+1 day')`, f, t).
		Scan(&c.completed, &c.withDue, &c.onTime)
	if err != nil {
		return c, err
	}
	err = db.QueryRowContext(ctx, `
SELECT AVG(1.0-MIN(1.0,ABS(done_actual_hours-done_estimate_hours)/done_estimate_hours))
FROM v_tickets WHERE completed_at>=? AND completed_at<date(?,'+1 day') AND done_estimate_hours>0 AND done_actual_hours>0`, f, t).
		Scan(&c.accuracy)
	if err != nil {
		return c, err
	}
	var secs sql.NullInt64
	if err = db.QueryRowContext(ctx, `SELECT SUM(duration_sec) FROM time_entries WHERE ended_at IS NOT NULL AND started_at>=? AND started_at<date(?,'+1 day')`, f, t).Scan(&secs); err != nil {
		return c, err
	}
	c.focusHours = float64(secs.Int64) / 3600
	end := to
	if today.Before(end) {
		end = today
	}
	c.focusTarget = float64(weekdays(from, end)) * float64(targetMin) / 60
	var done, missed int
	err = db.QueryRowContext(ctx, `SELECT COALESCE(SUM(completed),0), COALESCE(SUM(missed),0) FROM v_schedule WHERE kind!='Deadline' AND start_at>=? AND start_at<date(?,'+1 day')`, f, t).
		Scan(&done, &missed)
	c.eventsDone, c.events = done, done+missed
	return c, err
}

func clamp100(f float64) float64 { return math.Max(0, math.Min(100, f)) }

func components(cur, prev counts, open, overdue int) []Component {
	cs := []Component{}
	// 1. On-time delivery
	c := Component{Key: "on_time", Label: "On-time delivery", Weight: 25}
	if cur.withDue > 0 {
		r := float64(cur.onTime) / float64(cur.withDue)
		c.Available, c.Score = true, clamp100(r*100)
		c.Value = fmt.Sprintf("%.0f%%", r*100)
		c.Detail = fmt.Sprintf("%d of %d tickets with a due date finished on time", cur.onTime, cur.withDue)
	} else {
		c.Detail = "No finished tickets with due dates in this period"
	}
	cs = append(cs, c)
	// 2. Throughput vs previous period
	c = Component{Key: "throughput", Label: "Throughput trend", Weight: 20}
	switch {
	case prev.completed > 0:
		r := float64(cur.completed) / float64(prev.completed)
		c.Available, c.Score = true, clamp100(r*100)
		c.Value = fmt.Sprintf("%d vs %d", cur.completed, prev.completed)
		c.Detail = "Tickets completed compared with the previous period (matching or beating it scores 100)"
	case cur.completed > 0:
		c.Available, c.Score, c.Value = true, 100, fmt.Sprintf("%d", cur.completed)
		c.Detail = "No finished tickets in the previous period to compare against"
	default:
		c.Detail = "No tickets finished in this or the previous period"
	}
	cs = append(cs, c)
	// 3. Estimate accuracy
	c = Component{Key: "accuracy", Label: "Estimate accuracy", Weight: 15}
	if cur.accuracy.Valid {
		c.Available, c.Score = true, clamp100(cur.accuracy.Float64*100)
		c.Value = fmt.Sprintf("%.0f%%", cur.accuracy.Float64*100)
		c.Detail = "How close tracked time was to the estimate on finished tickets"
	} else {
		c.Detail = "Needs finished tickets that have both an estimate and tracked time"
	}
	cs = append(cs, c)
	// 4. Focus time vs goal
	c = Component{Key: "focus", Label: "Focus time vs goal", Weight: 20}
	if cur.focusTarget > 0 {
		r := cur.focusHours / cur.focusTarget
		c.Available, c.Score = true, clamp100(r*100)
		c.Value = fmt.Sprintf("%.1f / %.1f h", cur.focusHours, cur.focusTarget)
		c.Detail = "Tracked hours against the daily focus goal over working days so far"
	} else {
		c.Detail = "No working days elapsed in this period"
	}
	cs = append(cs, c)
	// 5. Schedule adherence
	c = Component{Key: "schedule", Label: "Schedule adherence", Weight: 10}
	if cur.events > 0 {
		r := float64(cur.eventsDone) / float64(cur.events)
		c.Available, c.Score = true, clamp100(r*100)
		c.Value = fmt.Sprintf("%d / %d", cur.eventsDone, cur.events)
		c.Detail = "Scheduled blocks marked done once their time has passed"
	} else {
		c.Detail = "No scheduled blocks have elapsed in this period"
	}
	cs = append(cs, c)
	// 6. Backlog health
	c = Component{Key: "backlog", Label: "Backlog health", Weight: 10}
	if open > 0 {
		r := 1 - float64(overdue)/float64(open)
		c.Available, c.Score = true, clamp100(r*100)
		c.Value = fmt.Sprintf("%d overdue of %d open", overdue, open)
		c.Detail = "Share of open tickets that are not past their due date"
	} else {
		c.Detail = "No open tickets"
	}
	cs = append(cs, c)
	return cs
}

func weighted(cs []Component) float64 {
	var w, s float64
	for _, c := range cs {
		if c.Available {
			w += c.Weight
			s += c.Score * c.Weight
		}
	}
	if w == 0 {
		return 0
	}
	return math.Round(s/w*10) / 10
}

// Grade maps a score to a label.
func Grade(score float64) string {
	switch {
	case score >= 85:
		return "Excellent"
	case score >= 70:
		return "Good"
	case score >= 50:
		return "Fair"
	}
	return "Needs attention"
}

// ComputePerformance scores the period [from, to] (inclusive dates) and
// compares it with the equally long period right before it.
func ComputePerformance(ctx context.Context, db *sql.DB, from, to, now time.Time, targetMin int) (Performance, error) {
	from = time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, from.Location())
	to = time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, to.Location())
	if to.Before(from) {
		return Performance{}, fmt.Errorf("%w: to is before from", ErrBadQuery)
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	days := int(to.Sub(from).Hours()/24) + 1
	pFrom, pTo := from.AddDate(0, 0, -days), from.AddDate(0, 0, -1)

	cur, err := gather(ctx, db, from, to, today, targetMin)
	if err != nil {
		return Performance{}, err
	}
	prev, err := gather(ctx, db, pFrom, pTo, today, targetMin)
	if err != nil {
		return Performance{}, err
	}
	var open, overdue int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(is_overdue),0) FROM v_tickets WHERE is_done=0`).Scan(&open, &overdue); err != nil {
		return Performance{}, err
	}
	cs := components(cur, prev, open, overdue)
	pcs := components(prev, counts{}, open, overdue)
	// The previous period has no baseline of its own; leave throughput out of its score.
	for i := range pcs {
		if pcs[i].Key == "throughput" {
			pcs[i].Available = false
		}
	}
	p := Performance{
		From: from.Format(dayLayout), To: to.Format(dayLayout),
		Score: weighted(cs), PrevScore: weighted(pcs),
		Components: cs, Completed: cur.completed, CompletedPrev: prev.completed,
		FocusHours: math.Round(cur.focusHours*10) / 10, FocusTarget: math.Round(cur.focusTarget*10) / 10,
		OpenTickets: open, Overdue: overdue,
	}
	p.Delta = math.Round((p.Score-p.PrevScore)*10) / 10
	p.Grade = Grade(p.Score)

	if p.Daily, err = daily(ctx, db, from, to); err != nil {
		return p, err
	}
	if p.StreakDays, err = streak(ctx, db, today); err != nil {
		return p, err
	}
	p.Summary = summarize(p, cs)
	return p, nil
}

func daily(ctx context.Context, db *sql.DB, from, to time.Time) ([]DayPoint, error) {
	idx := map[string]*DayPoint{}
	var out []DayPoint
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		out = append(out, DayPoint{Date: d.Format(dayLayout)})
	}
	for i := range out {
		idx[out[i].Date] = &out[i]
	}
	f, t := from.Format(dayLayout), to.Format(dayLayout)
	rows, err := db.QueryContext(ctx, `SELECT substr(started_at,1,10), SUM(duration_sec)/3600.0 FROM time_entries WHERE ended_at IS NOT NULL AND started_at>=? AND started_at<date(?,'+1 day') GROUP BY 1`, f, t)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var d string
		var h float64
		if err := rows.Scan(&d, &h); err != nil {
			rows.Close()
			return nil, err
		}
		if p, ok := idx[d]; ok {
			p.FocusHours = math.Round(h*100) / 100
		}
	}
	rows.Close()
	rows, err = db.QueryContext(ctx, `SELECT substr(completed_at,1,10), COUNT(*) FROM tickets WHERE status='done' AND completed_at>=? AND completed_at<date(?,'+1 day') GROUP BY 1`, f, t)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var d string
		var n int
		if err := rows.Scan(&d, &n); err != nil {
			return nil, err
		}
		if p, ok := idx[d]; ok {
			p.Completed = n
		}
	}
	return out, rows.Err()
}

// streak counts consecutive active working days ending today (or yesterday
// when today has no activity yet). Weekends neither extend nor break it.
func streak(ctx context.Context, db *sql.DB, today time.Time) (int, error) {
	from := today.AddDate(0, 0, -400)
	active := map[string]bool{}
	for _, q := range []string{
		`SELECT DISTINCT substr(started_at,1,10) FROM time_entries WHERE ended_at IS NOT NULL AND started_at>=?`,
		`SELECT DISTINCT substr(completed_at,1,10) FROM tickets WHERE status='done' AND completed_at>=?`,
	} {
		rows, err := db.QueryContext(ctx, q, from.Format(dayLayout))
		if err != nil {
			return 0, err
		}
		for rows.Next() {
			var d string
			if err := rows.Scan(&d); err != nil {
				rows.Close()
				return 0, err
			}
			active[d] = true
		}
		rows.Close()
	}
	n := 0
	d := today
	if !active[d.Format(dayLayout)] {
		d = d.AddDate(0, 0, -1)
	}
	for ; d.After(from); d = d.AddDate(0, 0, -1) {
		if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
			if active[d.Format(dayLayout)] {
				n++
			}
			continue
		}
		if !active[d.Format(dayLayout)] {
			break
		}
		n++
	}
	return n, nil
}

func summarize(p Performance, cs []Component) []string {
	out := []string{fmt.Sprintf("Your performance score is %.0f (%s).", p.Score, p.Grade)}
	switch {
	case p.Delta >= 2:
		out = append(out, fmt.Sprintf("That is up %.1f points on the previous period.", p.Delta))
	case p.Delta <= -2:
		out = append(out, fmt.Sprintf("That is down %.1f points on the previous period.", -p.Delta))
	default:
		out = append(out, "That is about level with the previous period.")
	}
	var best, worst *Component
	for i := range cs {
		if !cs[i].Available {
			continue
		}
		if best == nil || cs[i].Score > best.Score {
			best = &cs[i]
		}
		if worst == nil || cs[i].Score < worst.Score {
			worst = &cs[i]
		}
	}
	if best != nil && worst != nil && best != worst {
		out = append(out, fmt.Sprintf("Strongest area: %s (%.0f). Biggest opportunity: %s (%.0f).", best.Label, best.Score, worst.Label, worst.Score))
	}
	if p.Overdue > 0 {
		out = append(out, fmt.Sprintf("%d open %s overdue.", p.Overdue, plural(p.Overdue, "ticket is", "tickets are")))
	}
	if p.StreakDays >= 3 {
		out = append(out, fmt.Sprintf("You are on a %d-day activity streak.", p.StreakDays))
	}
	return out
}
