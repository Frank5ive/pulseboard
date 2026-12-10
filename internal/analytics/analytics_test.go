package analytics

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"pulseboard/internal/store"
)

func seeded(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.SeedDemo(7); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestBuildRejectsUnknownAndInjection(t *testing.T) {
	cases := map[string]Query{
		"unknown dataset":   {Dataset: "users", Measures: []Measure{{Field: "x"}}},
		"empty":             {Dataset: "tickets"},
		"measure as dim":    {Dataset: "tickets", Dims: []string{"done"}, Measures: []Measure{{Field: "tickets"}}},
		"dim as measure":    {Dataset: "tickets", Measures: []Measure{{Field: "project"}}},
		"sql in dim":        {Dataset: "tickets", Dims: []string{"project; DROP TABLE tickets"}, Measures: []Measure{{Field: "tickets"}}},
		"sql in agg":        {Dataset: "tickets", Measures: []Measure{{Field: "tickets", Agg: "sum) FROM tickets; --"}}},
		"sql in filter":     {Dataset: "tickets", Measures: []Measure{{Field: "tickets"}}, Filters: []Filter{{Field: "1=1 OR x", Op: "eq", Values: []string{"a"}}}},
		"bad op":            {Dataset: "tickets", Measures: []Measure{{Field: "tickets"}}, Filters: []Filter{{Field: "project", Op: "; --", Values: []string{"a"}}}},
		"bad grain":         {Dataset: "tickets", Dims: []string{"created_at:decade"}, Measures: []Measure{{Field: "tickets"}}},
		"grain on text":     {Dataset: "tickets", Dims: []string{"project:week"}, Measures: []Measure{{Field: "tickets"}}},
		"sort out of range": {Dataset: "tickets", Dims: []string{"project"}, Measures: []Measure{{Field: "tickets"}}, SortBy: "m7"},
		"too many dims":     {Dataset: "tickets", Dims: []string{"project", "type", "status", "priority"}, Measures: []Measure{{Field: "tickets"}}},
	}
	for name, q := range cases {
		if _, _, _, err := Build(q); !errors.Is(err, ErrBadQuery) {
			t.Errorf("%s: want ErrBadQuery, got %v", name, err)
		}
	}
}

func TestFilterValuesAreBoundNotInterpolated(t *testing.T) {
	q := Query{Dataset: "tickets", Measures: []Measure{{Field: "tickets"}},
		Filters: []Filter{{Field: "project", Op: "eq", Values: []string{"x' OR '1'='1"}}}}
	sql, args, _, err := Build(q)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sql, "OR '1'") || len(args) != 1 {
		t.Fatalf("value leaked into SQL: %s %v", sql, args)
	}
}

func TestRunAgainstSeed(t *testing.T) {
	db := seeded(t)
	ctx := context.Background()

	res, err := Run(ctx, db.DB, Query{Dataset: "tickets", Dims: []string{"status"}, Measures: []Measure{{Field: "tickets", Agg: "sum"}}})
	if err != nil {
		t.Fatal(err)
	}
	var total int64
	for _, r := range res.Rows {
		total += r[1].(int64)
	}
	var want int64
	db.QueryRow(`SELECT COUNT(*) FROM tickets`).Scan(&want)
	if total != want {
		t.Fatalf("status breakdown sums to %d, want %d", total, want)
	}

	// Every supported grain must produce valid SQL.
	for g := range grains {
		if _, err := Run(ctx, db.DB, Query{Dataset: "time", Dims: []string{"started_at:" + g}, Measures: []Measure{{Field: "hours", Agg: "sum"}}}); err != nil {
			t.Errorf("grain %s: %v", g, err)
		}
	}
	// Weekday ordering is Mon..Sun, not alphabetical.
	res, err = Run(ctx, db.DB, Query{Dataset: "time", Dims: []string{"started_at:weekday"}, Measures: []Measure{{Field: "hours"}}})
	if err != nil {
		t.Fatal(err)
	}
	order := ""
	for _, r := range res.Rows {
		order += r[0].(string)[:1]
	}
	if !strings.HasPrefix(order, "MTWTF") {
		t.Fatalf("weekday order = %q", order)
	}

	// Every catalog measure (including calculated ones) must execute on every dataset.
	for _, ds := range Catalog() {
		for _, f := range ds.Fields {
			if f.Kind != KindMeasure {
				continue
			}
			if _, err := Run(ctx, db.DB, Query{Dataset: ds.ID, Measures: []Measure{{Field: f.Name, Agg: "sum"}}}); err != nil {
				t.Errorf("%s.%s: %v", ds.ID, f.Name, err)
			}
		}
	}
	// Two-dimension + filters + date range + limit.
	res, err = Run(ctx, db.DB, Query{Dataset: "tickets", Dims: []string{"project", "type"}, Measures: []Measure{{Field: "on_time_rate"}},
		Filters: []Filter{{Field: "status", Op: "in", Values: []string{"Done"}}}, From: "2000-01-01", To: "2099-12-31", Limit: 5})
	if err != nil || len(res.Rows) == 0 || len(res.Rows) > 5 {
		t.Fatalf("complex query: %v rows=%d", err, len(res.Rows))
	}
}

func TestAnomalyDetection(t *testing.T) {
	pts := make([]Point, 30)
	for i := range pts {
		pts[i] = Point{Label: "d", Value: 10 + float64(i%3)}
	}
	pts[17].Value = 80
	an := DetectAnomalies(pts)
	if len(an) != 1 || an[0].Index != 17 || an[0].Direction != "spike" {
		t.Fatalf("anomalies = %+v", an)
	}
	flat := make([]Point, 20)
	for i := range flat {
		flat[i] = Point{Value: 5}
	}
	if got := DetectAnomalies(flat); len(got) != 0 {
		t.Fatalf("flat series flagged: %+v", got)
	}
	if got := DetectAnomalies(pts[:4]); len(got) != 0 {
		t.Fatal("too-short series should not be analysed")
	}
}

func TestForecastFollowsTrend(t *testing.T) {
	pts := make([]Point, 12)
	for i := range pts {
		pts[i] = Point{Label: time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC).AddDate(0, 0, 7*i).Format("2006-01-02"), Value: 10 + 2*float64(i)}
	}
	fc := Forecast(pts, "week", 3)
	if len(fc) != 3 {
		t.Fatalf("len = %d", len(fc))
	}
	if fc[0].Label != "2026-03-30" {
		t.Fatalf("first forecast label = %s", fc[0].Label)
	}
	// Perfect line: next values are 34, 36, 38.
	for i, want := range []float64{34, 36, 38} {
		if math.Abs(fc[i].Value-want) > 1.5 {
			t.Errorf("forecast[%d] = %.2f want ≈%.0f", i, fc[i].Value, want)
		}
		if fc[i].Lower > fc[i].Value || fc[i].Upper < fc[i].Value {
			t.Errorf("band does not contain forecast: %+v", fc[i])
		}
	}
	if got := Forecast(pts[:3], "week", 3); len(got) != 0 {
		t.Fatal("must refuse to forecast from 3 points")
	}
	if m := Forecast(pts, "month", 1); len(m) != 1 {
		t.Fatal("month grain")
	}
}

func TestAnalyzeProducesNarrative(t *testing.T) {
	db := seeded(t)
	ctx := context.Background()
	in, err := Analyze(ctx, db.DB, Query{Dataset: "time", Dims: []string{"started_at:week"}, Measures: []Measure{{Field: "hours"}}}, 4)
	if err != nil {
		t.Fatal(err)
	}
	wantFC := 4
	if in.Partial {
		wantFC++ // the in-progress bucket is forecast too
	}
	if len(in.Narrative) < 3 || len(in.Forecast) != wantFC || in.Trend == "" {
		t.Fatalf("time insights incomplete: %+v", in)
	}
	in, err = Analyze(ctx, db.DB, Query{Dataset: "time", Dims: []string{"project"}, Measures: []Measure{{Field: "hours"}}}, 0)
	if err != nil || len(in.Narrative) < 2 || !strings.Contains(in.Narrative[0], "highest") {
		t.Fatalf("category insights: %v %+v", err, in)
	}
	if _, err := Analyze(ctx, db.DB, Query{Dataset: "time", Dims: []string{"project"}}, 0); err != nil {
		t.Fatalf("dimension-only query must not panic: %v", err)
	}
	in, err = Analyze(ctx, db.DB, Query{Dataset: "tickets", Measures: []Measure{{Field: "done"}}}, 0)
	if err != nil || len(in.Narrative) != 1 {
		t.Fatalf("kpi insights: %v %+v", err, in)
	}
}

func TestPerformanceScore(t *testing.T) {
	db := seeded(t)
	now := time.Now()
	p, err := ComputePerformance(context.Background(), db.DB, now.AddDate(0, 0, -29), now, now, 240)
	if err != nil {
		t.Fatal(err)
	}
	if p.Score <= 0 || p.Score > 100 || p.Grade == "" || len(p.Components) != 6 || len(p.Daily) != 30 {
		t.Fatalf("unexpected performance: %+v", p)
	}
	var w float64
	for _, c := range p.Components {
		if c.Available {
			w += c.Weight
			if c.Score < 0 || c.Score > 100 {
				t.Errorf("component %s out of range: %v", c.Key, c.Score)
			}
		}
	}
	if w == 0 || len(p.Summary) == 0 {
		t.Fatal("no weighted components or summary")
	}
	if _, err := ComputePerformance(context.Background(), db.DB, now, now.AddDate(0, 0, -1), now, 240); err == nil {
		t.Fatal("reversed range must fail")
	}
}

func TestPerformanceEmptyDB(t *testing.T) {
	db, _ := store.Open(":memory:")
	defer db.Close()
	now := time.Now()
	p, err := ComputePerformance(context.Background(), db.DB, now.AddDate(0, 0, -6), now, now, 240)
	if err != nil {
		t.Fatal(err)
	}
	if p.Score != 0 || p.Grade != "Needs attention" || p.StreakDays != 0 {
		t.Fatalf("empty db: %+v", p)
	}
}

func TestGrade(t *testing.T) {
	for s, want := range map[float64]string{95: "Excellent", 85: "Excellent", 70: "Good", 50: "Fair", 10: "Needs attention"} {
		if got := Grade(s); got != want {
			t.Errorf("Grade(%v) = %s, want %s", s, got, want)
		}
	}
}

func TestPartialLastBucket(t *testing.T) {
	cols := []Column{{Name: "created_at:week", Kind: KindDate}, {Name: "m0", Kind: KindMeasure}}
	old := Now
	defer func() { Now = old }()
	// Wednesday 2026-12-02: the week starting Mon 2026-11-30 is still running.
	Now = func() time.Time { return time.Date(2026, 12, 2, 10, 0, 0, 0, time.Local) }
	if !lastBucketPartial(cols, [][]any{{"2026-11-23", int64(1)}, {"2026-11-30", int64(1)}}) {
		t.Error("current week must be partial")
	}
	if lastBucketPartial(cols, [][]any{{"2026-11-16", int64(1)}, {"2026-11-23", int64(1)}}) {
		t.Error("a finished week must not be partial")
	}
	month := []Column{{Name: "created_at:month", Kind: KindDate}}
	if !lastBucketPartial(month, [][]any{{"2026-12", int64(1)}}) || lastBucketPartial(month, [][]any{{"2026-11", int64(1)}}) {
		t.Error("month partial detection wrong")
	}
	if lastBucketPartial([]Column{{Name: "project", Kind: KindDimension}}, [][]any{{"x"}}) {
		t.Error("non-date dimension is never partial")
	}
}

func TestAnalyzeExcludesPartialPeriod(t *testing.T) {
	db := seeded(t)
	in, err := Analyze(context.Background(), db.DB, Query{Dataset: "time", Dims: []string{"started_at:week"}, Measures: []Measure{{Field: "hours"}}}, 3)
	if err != nil {
		t.Fatal(err)
	}
	if !in.Partial {
		t.Skip("current week has no data bucket; nothing to exclude")
	}
	if len(in.Forecast) != 4 { // horizon + the in-progress bucket itself
		t.Fatalf("forecast len = %d, want 4", len(in.Forecast))
	}
	if in.Forecast[0].Label != in.Series[len(in.Series)-1].Label {
		t.Fatalf("forecast should start at the in-progress bucket: %s vs %s", in.Forecast[0].Label, in.Series[len(in.Series)-1].Label)
	}
}
