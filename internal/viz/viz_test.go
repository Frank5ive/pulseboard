package viz

import (
	"encoding/xml"
	"io"
	"strings"
	"testing"

	"pulseboard/internal/analytics"
)

func dimCol(name, label, kind string) analytics.Column {
	return analytics.Column{Name: name, Label: label, Kind: kind, Format: "text"}
}
func mCol(label, format string) analytics.Column {
	return analytics.Column{Name: "m", Label: label, Kind: analytics.KindMeasure, Format: format}
}

func oneDim() analytics.Result {
	return analytics.Result{
		Columns: []analytics.Column{dimCol("project", "Project", analytics.KindDimension), mCol("Hours", "hours"), mCol("Tickets", "number"), mCol("Size", "number")},
		Rows:    [][]any{{"Alpha", 12.5, int64(4), int64(10)}, {"Beta", 3.25, int64(9), int64(3)}, {"Gamma", 0.0, int64(1), int64(1)}},
	}
}

func twoDim() analytics.Result {
	return analytics.Result{
		Columns: []analytics.Column{dimCol("d", "Day", analytics.KindDimension), dimCol("t", "Type", analytics.KindDimension), mCol("Count", "number")},
		Rows:    [][]any{{"Mon", "bug", int64(3)}, {"Mon", "task", int64(5)}, {"Tue", "task", int64(2)}, {"Wed", "bug", int64(7)}},
	}
}

func timeSeries(n int, partial bool) analytics.Result {
	res := analytics.Result{Columns: []analytics.Column{dimCol("created_at:week", "Created (week)", analytics.KindDate), mCol("Tickets", "number")}, Partial: partial}
	for i := 0; i < n; i++ {
		res.Rows = append(res.Rows, []any{"2026-01-" + string(rune('0'+i/10)) + string(rune('0'+i%10)), int64(5 + i%4)})
	}
	return res
}

// svgWellFormed parses the output as XML so unbalanced tags or bad attributes fail loudly.
func svgWellFormed(t *testing.T, name, s string) {
	t.Helper()
	if !strings.HasPrefix(s, "<svg") {
		return
	}
	d := xml.NewDecoder(strings.NewReader(s))
	for {
		_, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Errorf("%s: not well-formed SVG: %v\n%.300s", name, err, s)
			return
		}
	}
}

func TestEveryTypeRendersCleanly(t *testing.T) {
	inputs := map[string]analytics.Result{"one": oneDim(), "two": twoDim(), "series": timeSeries(14, false), "partial": timeSeries(14, true)}
	for _, ty := range Types {
		for name, res := range inputs {
			out := string(Render(ty.ID, res, Options{}))
			if out == "" {
				t.Errorf("%s/%s: empty output", ty.ID, name)
			}
			if strings.Contains(out, "NaN") || strings.Contains(out, "Inf") {
				t.Errorf("%s/%s: contains NaN/Inf: %.200s", ty.ID, name, out)
			}
			svgWellFormed(t, ty.ID+"/"+name, out)
		}
	}
}

func TestEmptyAndDegenerateInputs(t *testing.T) {
	cases := map[string]analytics.Result{
		"no columns": {},
		"no rows":    {Columns: oneDim().Columns},
		"zeros":      {Columns: oneDim().Columns, Rows: [][]any{{"A", 0.0, int64(0), int64(0)}}},
		"nulls":      {Columns: oneDim().Columns, Rows: [][]any{{nil, nil, nil, nil}}},
		"one point":  timeSeries(1, false),
	}
	for name, res := range cases {
		for _, ty := range Types {
			out := string(Render(ty.ID, res, Options{}))
			if strings.Contains(out, "NaN") || strings.Contains(out, "Inf") {
				t.Errorf("%s/%s: NaN/Inf", ty.ID, name)
			}
			svgWellFormed(t, ty.ID+"/"+name, out)
		}
	}
}

func TestLabelsAreEscaped(t *testing.T) {
	res := oneDim()
	res.Rows[0][0] = `<script>alert(1)</script>"&`
	for _, ty := range Types {
		out := string(Render(ty.ID, res, Options{}))
		if strings.Contains(out, "<script>") || strings.Contains(out, `"&`) && !strings.Contains(out, "&#34;&amp;") {
			t.Errorf("%s: label not escaped: %.200s", ty.ID, out)
		}
		svgWellFormed(t, ty.ID, out)
	}
}

func TestGaugeArcNeverUsesLargeArcFlag(t *testing.T) {
	// Regression: a gauge spans 180 degrees, so values over 50% must not flip the arc.
	res := analytics.Result{Columns: []analytics.Column{mCol("Rate", "percent")}, Rows: [][]any{{84.1}}}
	out := string(Render("gauge", res, Options{}))
	if strings.Contains(out, " 0 1 1 ") {
		t.Fatalf("gauge uses the large-arc flag: %s", out)
	}
	if !strings.Contains(out, "84.1%") {
		t.Fatalf("gauge label missing: %s", out)
	}
}

func TestLineOverlaysForecastAndAnomalies(t *testing.T) {
	res := timeSeries(12, true)
	fc := []analytics.ForecastPoint{{Label: res.Rows[11][0].(string), Value: 6, Lower: 3, Upper: 9}, {Label: "2026-02-01", Value: 7, Lower: 2, Upper: 12}}
	out := string(Render("line", res, Options{Forecast: fc, Anomalies: []analytics.Anomaly{{Index: 3}}}))
	svgWellFormed(t, "line+forecast", out)
	for _, want := range []string{"Forecast:", "Unusual value", "(period still in progress)", "stroke-dasharray"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in line chart", want)
		}
	}
}

func TestKPIComparesCompletePeriods(t *testing.T) {
	res := timeSeries(6, true)
	res.Rows = [][]any{{"a", int64(10)}, {"b", int64(20)}, {"c", int64(1)}}
	out := string(Render("kpi", res, Options{}))
	if !strings.Contains(out, "last full period") || !strings.Contains(out, "▲ 100.0%") {
		t.Fatalf("KPI should compare 20 vs 10 and ignore the partial 1: %s", out)
	}
}

func TestTableTotalsAndFormatting(t *testing.T) {
	out := string(Render("table", oneDim(), Options{Totals: true}))
	for _, want := range []string{"<tfoot>", "Total", "15.8 h", ">14<"} {
		if !strings.Contains(out, want) {
			t.Errorf("table missing %q:\n%s", want, out)
		}
	}
}

func TestFmtNum(t *testing.T) {
	cases := []struct {
		v      any
		format string
		want   string
	}{
		{49.5, "percent", "49.5%"}, {70.0, "percent", "70%"}, {12.345, "hours", "12.3 h"}, {int64(7), "number", "7"},
		{1234567.0, "number", "1,234,567"}, {0.125, "number", "0.13"}, {nil, "number", "–"}, {"txt", "text", "txt"},
	}
	for _, c := range cases {
		if got := FmtNum(c.v, c.format); got != c.want {
			t.Errorf("FmtNum(%v,%s) = %q, want %q", c.v, c.format, got, c.want)
		}
	}
}

func TestDial(t *testing.T) {
	comps := []analytics.Component{
		{Label: "A", Score: 90, Available: true, Value: "90%"}, {Label: "B", Score: 40, Available: true, Value: "40%"}, {Label: "C"},
		{Label: "D", Score: 60, Available: true}, {Label: "E", Score: 100, Available: true}, {Label: "F", Score: 0, Available: true},
	}
	for _, score := range []float64{0, 55, 100} {
		out := string(Dial(comps, score))
		svgWellFormed(t, "dial", out)
		if strings.Contains(out, "NaN") {
			t.Fatal("dial has NaN")
		}
	}
	if !strings.Contains(string(Dial(comps, 55)), "no data yet") {
		t.Fatal("unavailable driver should say so")
	}
}
