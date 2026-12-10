package analytics

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// Point is one value of a time series.
type Point struct {
	Label string  `json:"label"`
	Value float64 `json:"value"`
}

// ForecastPoint is a projected value with a 95% band.
type ForecastPoint struct {
	Label string  `json:"label"`
	Value float64 `json:"value"`
	Lower float64 `json:"lower"`
	Upper float64 `json:"upper"`
}

// Anomaly is a point that deviates strongly from its neighbours.
type Anomaly struct {
	Index     int     `json:"index"`
	Label     string  `json:"label"`
	Value     float64 `json:"value"`
	Expected  float64 `json:"expected"`
	Score     float64 `json:"score"`
	Direction string  `json:"direction"` // spike | dip
}

// Insights is the ML-insights payload for one visual.
type Insights struct {
	Narrative []string        `json:"narrative"`
	Series    []Point         `json:"series,omitempty"`
	Anomalies []Anomaly       `json:"anomalies"`
	Forecast  []ForecastPoint `json:"forecast"`
	Trend     string          `json:"trend,omitempty"` // up | down | flat
	// Partial reports that the newest bucket is still in progress; it is
	// excluded from the trend, anomaly and forecast calculations.
	Partial bool `json:"partial,omitempty"`
}

// Analyze runs q and derives narrative, anomalies and (for date series) a forecast.
func Analyze(ctx context.Context, db *sql.DB, q Query, horizon int) (Insights, error) {
	res, err := Run(ctx, db, q)
	if err != nil {
		return Insights{}, err
	}
	in := Insights{Anomalies: []Anomaly{}, Forecast: []ForecastPoint{}}
	if len(res.Rows) == 0 || len(res.Columns) == 0 {
		in.Narrative = []string{"There is no data for the current selection."}
		return in, nil
	}
	nd := 0
	for _, c := range res.Columns {
		if c.Kind != KindMeasure {
			nd++
		}
	}
	if len(res.Columns) <= nd {
		in.Narrative = []string{fmt.Sprintf("%d distinct values.", len(res.Rows))}
		return in, nil
	}
	if nd == 0 {
		// KPI style result.
		in.Narrative = []string{fmt.Sprintf("%s is %s.", res.Columns[nd].Label, fmtVal(res.Rows[0][nd], res.Columns[nd].Format))}
		return in, nil
	}
	mc := res.Columns[nd]
	pts := make([]Point, 0, len(res.Rows))
	for _, r := range res.Rows {
		v, ok := toFloat(r[nd])
		if !ok {
			continue
		}
		pts = append(pts, Point{Label: fmt.Sprint(r[0]), Value: v})
	}
	if len(pts) == 0 {
		in.Narrative = []string{"There is no numeric data for the current selection."}
		return in, nil
	}
	in.Series = pts

	if res.Columns[0].Kind == KindDate {
		grain := "day"
		if _, g, ok := strings.Cut(res.Columns[0].Name, ":"); ok {
			grain = g
		}
		full := pts
		if res.Partial && len(pts) > 1 {
			full, in.Partial = pts[:len(pts)-1], true
		}
		in.Anomalies = DetectAnomalies(full)
		in.Trend = trend(full)
		if horizon > 0 && grain != "hour" && grain != "weekday" {
			// When the newest bucket is partial, forecast starts at it so the
			// chart shows the expected full-period value.
			h := horizon
			if in.Partial {
				h++
			}
			in.Forecast = Forecast(full, grain, h)
		}
		in.Narrative = timeNarrative(mc, full, in, grain)
		if in.Partial {
			in.Narrative = append([]string{fmt.Sprintf("The latest %s (%s) is still in progress, so it is left out of the comparisons below.", grain, pts[len(pts)-1].Label)}, in.Narrative...)
		}
	} else {
		in.Narrative = categoryNarrative(res.Columns[0], mc, pts)
	}
	return in, nil
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case int64:
		return float64(x), true
	case float64:
		return x, true
	case nil:
		return 0, false
	}
	return 0, false
}

func fmtVal(v any, format string) string {
	f, ok := toFloat(v)
	if !ok {
		return "n/a"
	}
	switch format {
	case "percent":
		return fmt.Sprintf("%.1f%%", f)
	case "hours":
		return fmt.Sprintf("%.1f h", f)
	}
	if f == math.Trunc(f) {
		return fmt.Sprintf("%.0f", f)
	}
	return fmt.Sprintf("%.2f", f)
}

func median(xs []float64) float64 {
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	n := len(s)
	if n == 0 {
		return 0
	}
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// DetectAnomalies flags points whose modified z-score (median/MAD) exceeds 3.5.
func DetectAnomalies(pts []Point) []Anomaly {
	out := []Anomaly{}
	if len(pts) < 6 {
		return out
	}
	vals := make([]float64, len(pts))
	for i, p := range pts {
		vals[i] = p.Value
	}
	med := median(vals)
	dev := make([]float64, len(vals))
	for i, v := range vals {
		dev[i] = math.Abs(v - med)
	}
	mad := median(dev)
	var mean, sd float64
	if mad == 0 {
		for _, v := range vals {
			mean += v
		}
		mean /= float64(len(vals))
		for _, v := range vals {
			sd += (v - mean) * (v - mean)
		}
		sd = math.Sqrt(sd / float64(len(vals)))
		if sd == 0 {
			return out
		}
	}
	for i, v := range vals {
		var z float64
		if mad > 0 {
			z = 0.6745 * (v - med) / mad
		} else {
			z = (v - mean) / sd
		}
		limit := 3.5
		if mad == 0 {
			limit = 3
		}
		if math.Abs(z) >= limit {
			dir := "spike"
			if z < 0 {
				dir = "dip"
			}
			out = append(out, Anomaly{Index: i, Label: pts[i].Label, Value: v, Expected: med, Score: math.Round(math.Abs(z)*100) / 100, Direction: dir})
		}
	}
	return out
}

func trend(pts []Point) string {
	if len(pts) < 3 {
		return "flat"
	}
	slope, _ := linreg(pts)
	mean := 0.0
	for _, p := range pts {
		mean += p.Value
	}
	mean /= float64(len(pts))
	if mean == 0 {
		return "flat"
	}
	rel := slope * float64(len(pts)) / math.Abs(mean) // total drift relative to level
	switch {
	case rel > 0.15:
		return "up"
	case rel < -0.15:
		return "down"
	}
	return "flat"
}

func linreg(pts []Point) (slope, intercept float64) {
	n := float64(len(pts))
	var sx, sy, sxy, sxx float64
	for i, p := range pts {
		x := float64(i)
		sx += x
		sy += p.Value
		sxy += x * p.Value
		sxx += x * x
	}
	d := n*sxx - sx*sx
	if d == 0 {
		return 0, sy / n
	}
	slope = (n*sxy - sx*sy) / d
	return slope, (sy - slope*sx) / n
}

// Forecast projects horizon future points using Holt's linear exponential
// smoothing with parameters chosen by grid search, plus a 95% band from the
// in-sample residual spread. Needs at least 5 points.
func Forecast(pts []Point, grain string, horizon int) []ForecastPoint {
	if len(pts) < 5 || horizon <= 0 {
		return []ForecastPoint{}
	}
	if horizon > 60 {
		horizon = 60
	}
	bestSSE := math.Inf(1)
	var bestL, bestB float64
	var resid []float64
	for a := 0.1; a <= 0.9; a += 0.1 {
		for b := 0.05; b <= 0.5; b += 0.05 {
			l, t := pts[0].Value, pts[1].Value-pts[0].Value
			var sse float64
			var rs []float64
			for i := 1; i < len(pts); i++ {
				pred := l + t
				e := pts[i].Value - pred
				rs = append(rs, e)
				sse += e * e
				nl := a*pts[i].Value + (1-a)*(l+t)
				t = b*(nl-l) + (1-b)*t
				l = nl
			}
			if sse < bestSSE {
				bestSSE, bestL, bestB, resid = sse, l, t, rs
			}
		}
	}
	var ss float64
	for _, e := range resid {
		ss += e * e
	}
	sd := math.Sqrt(ss / math.Max(1, float64(len(resid)-1)))
	last, _ := time.Parse("2006-01-02", normLabel(pts[len(pts)-1].Label, grain))
	out := make([]ForecastPoint, 0, horizon)
	cur := last
	for h := 1; h <= horizon; h++ {
		cur = step(cur, grain)
		v := bestL + float64(h)*bestB
		if v < 0 && allNonNegative(pts) {
			v = 0
		}
		band := 1.96 * sd * math.Sqrt(float64(h))
		lo := v - band
		if lo < 0 && allNonNegative(pts) {
			lo = 0
		}
		out = append(out, ForecastPoint{Label: labelFor(cur, grain), Value: round2(v), Lower: round2(lo), Upper: round2(v + band)})
	}
	return out
}

func allNonNegative(pts []Point) bool {
	for _, p := range pts {
		if p.Value < 0 {
			return false
		}
	}
	return true
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }

// normLabel turns a grain label back into a parseable date.
func normLabel(l, grain string) string {
	switch grain {
	case "year":
		return l + "-01-01"
	case "month":
		return l + "-01"
	case "quarter": // 2026-Q3
		if len(l) == 7 {
			q := int(l[6] - '0')
			return fmt.Sprintf("%s-%02d-01", l[:4], (q-1)*3+1)
		}
	}
	return l
}

func step(t time.Time, grain string) time.Time {
	switch grain {
	case "year":
		return t.AddDate(1, 0, 0)
	case "quarter":
		return t.AddDate(0, 3, 0)
	case "month":
		return t.AddDate(0, 1, 0)
	case "week":
		return t.AddDate(0, 0, 7)
	}
	return t.AddDate(0, 0, 1)
}

func labelFor(t time.Time, grain string) string {
	switch grain {
	case "year":
		return t.Format("2006")
	case "quarter":
		return fmt.Sprintf("%d-Q%d", t.Year(), (int(t.Month())+2)/3)
	case "month":
		return t.Format("2006-01")
	}
	return t.Format("2006-01-02")
}

func pctChange(from, to float64) (float64, bool) {
	if from == 0 {
		return 0, false
	}
	return (to - from) / math.Abs(from) * 100, true
}

func timeNarrative(mc Column, pts []Point, in Insights, grain string) []string {
	var out []string
	name := mc.Label
	last := pts[len(pts)-1]
	out = append(out, fmt.Sprintf("%s was %s in the latest %s (%s).", name, fmtVal(last.Value, mc.Format), grain, last.Label))
	if len(pts) >= 2 {
		prev := pts[len(pts)-2]
		if pc, ok := pctChange(prev.Value, last.Value); ok {
			dir := "up"
			if pc < 0 {
				dir = "down"
			}
			out = append(out, fmt.Sprintf("That is %s %.1f%% versus the previous %s (%s).", dir, math.Abs(pc), grain, fmtVal(prev.Value, mc.Format)))
		}
	}
	maxP, minP := pts[0], pts[0]
	var total float64
	for _, p := range pts {
		total += p.Value
		if p.Value > maxP.Value {
			maxP = p
		}
		if p.Value < minP.Value {
			minP = p
		}
	}
	out = append(out, fmt.Sprintf("Peak: %s on %s; low: %s on %s; average %s per %s.",
		fmtVal(maxP.Value, mc.Format), maxP.Label, fmtVal(minP.Value, mc.Format), minP.Label,
		fmtVal(total/float64(len(pts)), mc.Format), grain))
	switch in.Trend {
	case "up":
		out = append(out, "Over the selected period the overall trend is upward.")
	case "down":
		out = append(out, "Over the selected period the overall trend is downward.")
	default:
		out = append(out, "The overall trend is broadly flat.")
	}
	if n := len(in.Anomalies); n > 0 {
		a := in.Anomalies[0]
		out = append(out, fmt.Sprintf("%d unusual %s detected; the strongest is a %s on %s (%s vs. typical %s).",
			n, plural(n, "value", "values"), a.Direction, a.Label, fmtVal(a.Value, mc.Format), fmtVal(a.Expected, mc.Format)))
	}
	if len(in.Forecast) > 0 {
		f := in.Forecast[len(in.Forecast)-1]
		out = append(out, fmt.Sprintf("Forecast: about %s by %s (95%% range %s–%s).", fmtVal(f.Value, mc.Format), f.Label,
			fmtVal(f.Lower, mc.Format), fmtVal(f.Upper, mc.Format)))
	}
	return out
}

func categoryNarrative(dc, mc Column, pts []Point) []string {
	sorted := append([]Point(nil), pts...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Value > sorted[j].Value })
	var total float64
	for _, p := range pts {
		total += p.Value
	}
	var out []string
	top := sorted[0]
	line := fmt.Sprintf("%s has the highest %s at %s", top.Label, strings.ToLower(mc.Label), fmtVal(top.Value, mc.Format))
	if mc.Format != "percent" && total > 0 {
		line += fmt.Sprintf(" (%.0f%% of the total)", top.Value/total*100)
	}
	out = append(out, line+".")
	if len(sorted) > 1 {
		bot := sorted[len(sorted)-1]
		out = append(out, fmt.Sprintf("%s has the lowest at %s.", bot.Label, fmtVal(bot.Value, mc.Format)))
	}
	if len(sorted) >= 3 && mc.Format != "percent" && total > 0 {
		top3 := sorted[0].Value + sorted[1].Value + sorted[2].Value
		out = append(out, fmt.Sprintf("The top 3 %s values account for %.0f%% of the total across %d %s.",
			strings.ToLower(dc.Label), top3/total*100, len(pts), plural(len(pts), "item", "items")))
	}
	return out
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
