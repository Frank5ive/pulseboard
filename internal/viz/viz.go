// Package viz renders analytics query results as SVG (and a few HTML) visuals.
//
// Everything is generated on the server: tooltips are native <title> elements,
// animations are CSS, and colours are CSS variables, so charts follow the theme
// without any JavaScript. All text from data is HTML-escaped.
package viz

import (
	"fmt"
	"html"
	"html/template"
	"math"
	"sort"
	"strconv"
	"strings"

	"pulseboard/internal/analytics"
)

// Type describes a selectable visual.
type Type struct{ ID, Label string }

// Types lists every visual kind, in picker order.
var Types = []Type{
	{"kpi", "KPI"}, {"gauge", "Gauge"}, {"bar", "Bar"}, {"hbar", "Horizontal bar"}, {"stacked", "Stacked bar"}, {"line", "Line"},
	{"area", "Area"}, {"combo", "Combo"}, {"pie", "Pie"}, {"donut", "Donut"}, {"scatter", "Scatter"}, {"heatmap", "Heat map"},
	{"treemap", "Tree map"}, {"funnel", "Funnel"}, {"table", "Table"}, {"pivot", "Pivot table"},
}

// Options tunes one render.
type Options struct {
	Forecast  []analytics.ForecastPoint // line/area overlay
	Anomalies []analytics.Anomaly       // line/area markers
	Totals    bool                      // table: add a totals row
	Max       float64                   // gauge scale (0 = automatic)
	W, H      int                       // SVG viewBox size (0 = 640x320)
}

// Render draws res as visual type typ.
func Render(typ string, res analytics.Result, o Options) template.HTML {
	if o.W <= 0 {
		o.W = 640
	}
	if o.H <= 0 {
		o.H = 320
	}
	var out string
	switch {
	case len(res.Columns) == 0:
		out = empty("No data for this selection")
	case typ == "kpi":
		out = kpi(res)
	case typ == "gauge":
		out = gauge(res, o)
	case typ == "pie":
		out = pie(res, o, false)
	case typ == "donut":
		out = pie(res, o, true)
	case typ == "heatmap":
		out = heatmap(res, o)
	case typ == "treemap":
		out = treemap(res, o)
	case typ == "funnel":
		out = funnel(res, o)
	case typ == "scatter":
		out = scatter(res, o)
	case typ == "table":
		out = table(res, o)
	case typ == "pivot":
		out = pivot(res)
	default:
		out = cartesian(res, typ, o)
	}
	return template.HTML(out) //nolint:gosec // all dynamic text is escaped via esc()
}

// ---------- small helpers ----------

func esc(s string) string { return html.EscapeString(s) }
func empty(msg string) string {
	return `<div class="empty-viz">` + esc(msg) + `</div>`
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func num(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) }

func color(i int) string { return fmt.Sprintf("var(--s%d)", i%8+1) }

func toF(v any) float64 {
	switch x := v.(type) {
	case int64:
		return float64(x)
	case float64:
		return x
	case int:
		return float64(x)
	}
	return 0
}

func isNum(v any) bool {
	switch v.(type) {
	case int64, float64, int:
		return true
	}
	return false
}

func cell(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

// FmtNum formats a value for display according to a column format.
func FmtNum(v any, format string) string {
	if v == nil || !isNum(v) {
		if s := cell(v); s != "" {
			return s
		}
		return "–"
	}
	return fmtF(toF(v), format)
}

func fmtF(f float64, format string) string {
	trim := func(x float64, p int) string { return strconv.FormatFloat(x, 'f', p, 64) }
	switch format {
	case "percent":
		return trim(round(f, 1), -1) + "%"
	case "hours":
		return trim(round(f, 1), -1) + " h"
	}
	if math.Abs(f) >= 1000 {
		return groupThousands(math.Round(f*10) / 10)
	}
	return trim(round(f, 2), -1)
}

func round(f float64, p int) float64 { m := math.Pow(10, float64(p)); return math.Round(f*m) / m }

func groupThousands(f float64) string {
	s := strconv.FormatFloat(f, 'f', -1, 64)
	intPart, frac, _ := strings.Cut(s, ".")
	neg := strings.HasPrefix(intPart, "-")
	intPart = strings.TrimPrefix(intPart, "-")
	var b []byte
	for i, c := range []byte(intPart) {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			b = append(b, ',')
		}
		b = append(b, c)
	}
	out := string(b)
	if neg {
		out = "-" + out
	}
	if frac != "" {
		out += "." + frac
	}
	return out
}

func tfmt(v float64, format string) string {
	if math.Abs(v) >= 100 {
		v = math.Round(v)
	}
	return fmtF(v, format)
}

func niceMax(v float64) float64 {
	if v <= 0 {
		return 1
	}
	p := math.Pow(10, math.Floor(math.Log10(v)))
	f := v / p
	switch {
	case f <= 1:
		return p
	case f <= 2:
		return 2 * p
	case f <= 2.5:
		return 2.5 * p
	case f <= 5:
		return 5 * p
	}
	return 10 * p
}

func ticks(max float64, n int) []float64 {
	out := make([]float64, n+1)
	for i := range out {
		out[i] = max * float64(i) / float64(n)
	}
	return out
}

// sb is a tiny string builder with Printf.
type sb struct{ strings.Builder }

func (s *sb) f(format string, a ...any) { fmt.Fprintf(&s.Builder, format, a...) }

func svgOpen(o Options, label string) *sb {
	s := &sb{}
	s.f(`<svg class="chart" viewBox="0 0 %d %d" preserveAspectRatio="xMidYMid meet" role="img" aria-label="%s">`, o.W, o.H, esc(label))
	return s
}

// ---------- data shaping ----------

type series struct {
	name, format string
	values       []float64
}

type shaped struct {
	cats   []string
	series []series
	nd     int
	ms     []analytics.Column
}

var weekdayOrder = map[string]int{"Mon": 0, "Tue": 1, "Wed": 2, "Thu": 3, "Fri": 4, "Sat": 5, "Sun": 6}

func dimCount(cols []analytics.Column) int {
	n := 0
	for _, c := range cols {
		if c.Kind != analytics.KindMeasure {
			n++
		}
	}
	return n
}

func shape(res analytics.Result) shaped {
	cols := res.Columns
	nd := dimCount(cols)
	ms := cols[nd:]
	d := shaped{nd: nd, ms: ms}
	if nd == 2 && len(ms) >= 1 {
		idx := map[string]float64{}
		seen := map[string]bool{}
		var sers []string
		seenS := map[string]bool{}
		for _, r := range res.Rows {
			c, s := cell(r[0]), cell(r[1])
			if !seen[c] {
				seen[c] = true
				d.cats = append(d.cats, c)
			}
			if !seenS[s] {
				seenS[s] = true
				sers = append(sers, s)
			}
			idx[c+"\x00"+s] = toF(r[2])
		}
		if cols[1].Kind == analytics.KindDate { // hours/dates read chronologically; weekdays Mon..Sun
			sort.SliceStable(sers, func(i, j int) bool {
				a, aok := weekdayOrder[sers[i]]
				b, bok := weekdayOrder[sers[j]]
				if aok && bok {
					return a < b
				}
				return sers[i] < sers[j]
			})
		}
		for _, s := range sers {
			vals := make([]float64, len(d.cats))
			for i, c := range d.cats {
				vals[i] = idx[c+"\x00"+s]
			}
			d.series = append(d.series, series{name: s, format: ms[0].Format, values: vals})
		}
		return d
	}
	if nd == 0 {
		d.cats = []string{"Total"}
	} else {
		for _, r := range res.Rows {
			d.cats = append(d.cats, cell(r[0]))
		}
	}
	for i, m := range ms {
		vals := make([]float64, 0, len(res.Rows))
		for _, r := range res.Rows {
			vals = append(vals, toF(r[nd+i]))
		}
		d.series = append(d.series, series{name: m.Label, format: m.Format, values: vals})
	}
	return d
}

func legend(s *sb, names []string) float64 {
	if len(names) < 2 {
		return 0
	}
	x := 6.0
	for i, n := range names {
		if i >= 8 {
			break
		}
		s.f(`<rect x="%s" y="4" width="9" height="9" rx="2" fill="%s"/><text x="%s" y="12">%s</text>`, num(x), color(i), num(x+13), esc(trunc(n, 16)))
		x += 26 + float64(min(16, len([]rune(n))))*6
	}
	return 20
}

// ---------- cartesian: bar / hbar / stacked / line / area / combo ----------

func cartesian(res analytics.Result, typ string, o Options) string {
	d := shape(res)
	if len(d.cats) == 0 || len(d.series) == 0 {
		return empty("No data for this selection")
	}
	cats := append([]string(nil), d.cats...)
	ser := d.series
	var fc []analytics.ForecastPoint
	if (typ == "line" || typ == "area") && len(o.Forecast) > 0 && len(ser) == 1 {
		fc = o.Forecast
	}
	overlap := len(fc) > 0 && fc[0].Label == cats[len(cats)-1]
	if len(fc) > 0 {
		from := 0
		if overlap {
			from = 1
		}
		for _, p := range fc[from:] {
			cats = append(cats, p.Label)
		}
	}
	w, h := float64(o.W), float64(o.H)
	s := svgOpen(o, "Chart")
	horiz := typ == "hbar"
	var names []string
	if len(ser) > 1 {
		for _, x := range ser {
			names = append(names, x.name)
		}
	}
	top := 6 + legend(s, names)
	stacked := typ == "stacked"
	secondary := typ == "combo" && len(ser) > 1

	var vals []float64
	switch {
	case stacked:
		for i := range cats {
			sum := 0.0
			for _, x := range ser {
				if i < len(x.values) {
					sum += math.Max(0, x.values[i])
				}
			}
			vals = append(vals, sum)
		}
	default:
		for si, x := range ser {
			if secondary && si > 0 {
				continue
			}
			vals = append(vals, x.values...)
		}
	}
	maxV, minV := 0.0, 0.0
	for _, v := range vals {
		maxV, minV = math.Max(maxV, v), math.Min(minV, v)
	}
	for _, p := range fc {
		maxV = math.Max(maxV, p.Upper)
	}
	maxV = niceMax(maxV)
	if minV < 0 {
		minV = -niceMax(-minV)
	}
	format := ser[0].format
	longest := 0.0
	if horiz {
		for _, c := range cats {
			longest = math.Max(longest, float64(len([]rune(c))))
		}
		longest = math.Min(150, longest*6.2+8)
	}
	L, R, B := 46.0, 10.0, 26.0
	if horiz {
		L, R, B = longest, 26, 22
	} else if len(cats) > 8 {
		B = 52
	}
	if secondary {
		R = 46
	}
	pw, ph := w-L-R, h-top-B
	yScale := func(v float64) float64 { return top + ph - (v-minV)/(maxV-minV)*ph }
	xScale := func(v float64) float64 { return L + (v-minV)/(maxV-minV)*pw }
	band := ph / float64(len(cats))
	if !horiz {
		band = pw / float64(len(cats))
	}

	for _, t := range ticks(maxV-minV, 5) {
		t += minV
		if horiz {
			x := xScale(t)
			s.f(`<line x1="%s" x2="%s" y1="%s" y2="%s" class="axis"/><text x="%s" y="%s" text-anchor="middle">%s</text>`, num(x), num(x), num(top), num(top+ph), num(x), num(h-6), esc(tfmt(t, format)))
		} else {
			y := yScale(t)
			s.f(`<line x1="%s" x2="%s" y1="%s" y2="%s" class="axis"/><text x="%s" y="%s" text-anchor="end">%s</text>`, num(L), num(L+pw), num(y), num(y), num(L-6), num(y+4), esc(tfmt(t, format)))
		}
	}
	sMax := 0.0
	if secondary {
		for _, v := range ser[1].values {
			sMax = math.Max(sMax, v)
		}
		sMax = niceMax(sMax)
		for _, t := range ticks(sMax, 5) {
			s.f(`<text x="%s" y="%s">%s</text>`, num(w-R+6), num(top+ph-t/sMax*ph+4), esc(tfmt(t, ser[1].format)))
		}
	}
	// category labels
	perLabel := 60.0
	if len(cats) > 8 {
		perLabel = 34
	}
	fit := math.Floor(pw / perLabel)
	if horiz {
		fit = math.Floor(ph / 14)
	}
	every := int(math.Max(1, math.Ceil(float64(len(cats))/math.Max(1, fit))))
	for i, c := range cats {
		if i%every != 0 {
			continue
		}
		if horiz {
			s.f(`<text x="%s" y="%s" text-anchor="end">%s</text>`, num(L-6), num(top+band*(float64(i)+.5)+4), esc(trunc(c, 22)))
			continue
		}
		x, y := L+band*(float64(i)+.5), top+ph+14
		if len(cats) > 8 {
			s.f(`<text x="%s" y="%s" text-anchor="end" transform="rotate(-40 %s %s)">%s</text>`, num(x), num(y), num(x), num(y), esc(trunc(c, 14)))
		} else {
			s.f(`<text x="%s" y="%s" text-anchor="middle">%s</text>`, num(x), num(y), esc(trunc(c, 14)))
		}
	}

	nAct := len(ser[0].values)
	partial := res.Partial && nAct > 1 && d.nd == 1
	nBars := 0
	switch typ {
	case "bar", "hbar":
		nBars = len(ser)
	case "stacked", "combo":
		nBars = 1
	}
	bw := 0.0
	if nBars > 0 {
		bw = math.Max(2, band*.78/float64(nBars))
	}
	tipTxt := func(ci, si int) string {
		return fmt.Sprintf("%s\n%s: %s", cats[ci], ser[si].name, fmtF(ser[si].values[ci], ser[si].format))
	}
	drawBar := func(ci, si int, v, base float64) {
		off := band * .11
		if !stacked && typ != "combo" {
			off += bw * float64(si)
		}
		var x, y, rw, rh float64
		cls := "g"
		if horiz {
			y = top + band*float64(ci) + off
			x0, x1 := xScale(base), xScale(base+v)
			x, rw, rh, cls = math.Min(x0, x1), math.Abs(x1-x0), bw, "gh"
		} else {
			x = L + band*float64(ci) + off
			y0, y1 := yScale(base), yScale(base+v)
			y, rw, rh = math.Min(y0, y1), bw, math.Abs(y1-y0)
		}
		op, extra := "", ""
		if partial && ci == nAct-1 {
			op, extra = ` opacity=".45"`, "\n(period still in progress)"
		}
		s.f(`<rect x="%s" y="%s" width="%s" height="%s" rx="3" fill="%s" class="%s"%s><title>%s</title></rect>`,
			num(x), num(y), num(rw), num(rh), color(si), cls, op, esc(tipTxt(ci, si)+extra))
	}
	switch {
	case typ == "bar" || typ == "hbar":
		for si, x := range ser {
			for ci, v := range x.values {
				drawBar(ci, si, v, 0)
			}
		}
	case stacked:
		for ci := range cats {
			base := 0.0
			for si, x := range ser {
				if ci >= len(x.values) {
					continue
				}
				if v := math.Max(0, x.values[ci]); v > 0 {
					drawBar(ci, si, v, base)
					base += v
				}
			}
		}
	case typ == "combo":
		for ci, v := range ser[0].values {
			drawBar(ci, 0, v, 0)
		}
	}

	type ls struct {
		s  series
		si int
	}
	var lines []ls
	switch {
	case typ == "line" || typ == "area":
		for si, x := range ser {
			lines = append(lines, ls{x, si})
		}
	case secondary:
		for si := 1; si < len(ser); si++ {
			lines = append(lines, ls{ser[si], si})
		}
	}
	anom := map[int]bool{}
	for _, a := range o.Anomalies {
		anom[a.Index] = true
	}
	for _, l := range lines {
		x := l.s
		sc := yScale
		if secondary {
			sc = func(v float64) float64 { return top + ph - v/sMax*ph }
		}
		pts := make([][2]float64, len(x.values))
		for i, v := range x.values {
			pts[i] = [2]float64{L + band*(float64(i)+.5), sc(v)}
		}
		if len(pts) == 0 {
			continue
		}
		if typ == "area" {
			var d strings.Builder
			fmt.Fprintf(&d, "M%s,%s", num(pts[0][0]), num(yScale(0)))
			for _, p := range pts {
				fmt.Fprintf(&d, " L%s,%s", num(p[0]), num(p[1]))
			}
			fmt.Fprintf(&d, " L%s,%sZ", num(pts[len(pts)-1][0]), num(yScale(0)))
			s.f(`<path d="%s" fill="%s" opacity=".18"/>`, d.String(), color(l.si))
		}
		solid := pts
		if partial {
			solid = pts[:len(pts)-1]
		}
		s.f(`<path d="%s" fill="none" stroke="%s" stroke-width="2.4" stroke-linejoin="round" stroke-linecap="round" class="draw" style="--len:%d"/>`, pathD(solid), color(l.si), int(pathLen(solid))+2)
		if partial && len(pts) >= 2 {
			s.f(`<path d="%s" fill="none" stroke="%s" stroke-width="2" stroke-dasharray="2 3" opacity=".7"/>`, pathD(pts[len(pts)-2:]), color(l.si))
		}
		for i, p := range pts {
			isA := anom[i] && len(lines) == 1
			if len(pts) > 60 && !isA {
				continue
			}
			open := partial && i == nAct-1
			r, fill, stroke, sw := 3, color(l.si), "var(--panel)", "1"
			if isA {
				r, fill = 5, "var(--bad)"
			}
			if open {
				fill, stroke, sw = "var(--panel)", color(l.si), "1.5"
			}
			extra := ""
			if isA {
				extra += "\nUnusual value"
			}
			if open {
				extra += "\n(period still in progress)"
			}
			s.f(`<circle cx="%s" cy="%s" r="%d" fill="%s" stroke="%s" stroke-width="%s"><title>%s</title></circle>`, num(p[0]), num(p[1]), r, fill, stroke, sw, esc(tipTxt(i, l.si)+extra))
		}
		if len(fc) > 0 && len(lines) == 1 {
			n0 := len(x.values) - 1
			if overlap {
				n0--
			}
			start := pts[n0]
			type fpt struct{ x, y, hi, lo float64 }
			fp := make([]fpt, len(fc))
			for i, p := range fc {
				fp[i] = fpt{L + band*(float64(n0+1+i)+.5), yScale(p.Value), yScale(p.Upper), yScale(p.Lower)}
			}
			var band strings.Builder
			fmt.Fprintf(&band, "M%s,%s", num(start[0]), num(start[1]))
			for _, p := range fp {
				fmt.Fprintf(&band, " L%s,%s", num(p.x), num(p.hi))
			}
			for i := len(fp) - 1; i >= 0; i-- {
				fmt.Fprintf(&band, " L%s,%s", num(fp[i].x), num(fp[i].lo))
			}
			s.f(`<path d="%sZ" fill="%s" opacity=".14"/>`, band.String(), color(l.si))
			var mid strings.Builder
			fmt.Fprintf(&mid, "M%s,%s", num(start[0]), num(start[1]))
			for _, p := range fp {
				fmt.Fprintf(&mid, " L%s,%s", num(p.x), num(p.y))
			}
			s.f(`<path d="%s" fill="none" stroke="%s" stroke-width="2" stroke-dasharray="5 4"/>`, mid.String(), color(l.si))
			for i, p := range fp {
				s.f(`<circle cx="%s" cy="%s" r="3" fill="var(--panel)" stroke="%s" stroke-width="1.5"><title>%s</title></circle>`, num(p.x), num(p.y), color(l.si),
					esc(fmt.Sprintf("%s\nForecast: %s\nRange: %s – %s", fc[i].Label, fmtF(fc[i].Value, format), fmtF(fc[i].Lower, format), fmtF(fc[i].Upper, format))))
			}
		}
	}
	s.WriteString("</svg>")
	return s.String()
}

func pathD(pts [][2]float64) string {
	var b strings.Builder
	for i, p := range pts {
		if i == 0 {
			fmt.Fprintf(&b, "M%s,%s", num(p[0]), num(p[1]))
		} else {
			fmt.Fprintf(&b, " L%s,%s", num(p[0]), num(p[1]))
		}
	}
	return b.String()
}

func pathLen(pts [][2]float64) float64 {
	t := 0.0
	for i := 1; i < len(pts); i++ {
		t += math.Hypot(pts[i][0]-pts[i-1][0], pts[i][1]-pts[i-1][1])
	}
	return t
}

// ---------- pie / donut ----------

func pie(res analytics.Result, o Options, donut bool) string {
	d := shape(res)
	if len(d.cats) == 0 || len(d.series) == 0 {
		return empty("No data for this selection")
	}
	vals := make([]float64, len(d.series[0].values))
	total := 0.0
	for i, v := range d.series[0].values {
		vals[i] = math.Max(0, v)
		total += vals[i]
	}
	if total == 0 {
		return empty("No data for this selection")
	}
	w, h := float64(o.W), float64(o.H)
	s := svgOpen(o, "Share chart")
	r := math.Min(h/2-8, w*.32)
	cx, cy := math.Max(r+8, w*.35), h/2
	a0 := -math.Pi / 2
	pt := func(rad, a float64) (float64, float64) { return cx + rad*math.Cos(a), cy + rad*math.Sin(a) }
	for i, v := range vals {
		a1 := a0 + v/total*math.Pi*2
		large := 0
		if a1-a0 > math.Pi {
			large = 1
		}
		ri := 0.0
		if donut {
			ri = r * .58
		}
		var path string
		if len(vals) == 1 || v == total {
			path = fmt.Sprintf("M%s,%s a%s,%s 0 1,0 %s,0 a%s,%s 0 1,0 %s,0", num(cx-r), num(cy), num(r), num(r), num(2*r), num(r), num(r), num(-2*r))
			if donut {
				path += fmt.Sprintf(" M%s,%s a%s,%s 0 1,1 %s,0 a%s,%s 0 1,1 %s,0", num(cx-ri), num(cy), num(ri), num(ri), num(2*ri), num(ri), num(ri), num(-2*ri))
			}
		} else {
			x0, y0 := pt(r, a0)
			x1, y1 := pt(r, a1)
			x2, y2 := pt(ri, a1)
			x3, y3 := pt(ri, a0)
			path = fmt.Sprintf("M%s,%s A%s,%s 0 %d 1 %s,%s ", num(x0), num(y0), num(r), num(r), large, num(x1), num(y1))
			if donut {
				path += fmt.Sprintf("L%s,%s A%s,%s 0 %d 0 %s,%sZ", num(x2), num(y2), num(ri), num(ri), large, num(x3), num(y3))
			} else {
				path += fmt.Sprintf("L%s,%sZ", num(cx), num(cy))
			}
		}
		s.f(`<path d="%s" fill="%s" stroke="var(--panel)" stroke-width="1.5" fill-rule="evenodd"><title>%s</title></path>`, path, color(i),
			esc(fmt.Sprintf("%s\n%s (%.1f%%)", d.cats[i], fmtF(v, d.series[0].format), v/total*100)))
		a0 = a1
	}
	if donut {
		s.f(`<text x="%s" y="%s" text-anchor="middle" class="lbl" style="font-size:20px;font-weight:700">%s</text><text x="%s" y="%s" text-anchor="middle">total</text>`,
			num(cx), num(cy-2), esc(fmtF(total, d.series[0].format)), num(cx), num(cy+16))
	}
	lx := cx + r + 24
	y := math.Max(16, cy-float64(min(len(d.cats), 10))*10)
	for i, c := range d.cats {
		if i >= 10 {
			break
		}
		s.f(`<rect x="%s" y="%s" width="10" height="10" rx="2" fill="%s"/><text x="%s" y="%s" class="lbl">%s</text>`,
			num(lx), num(y-9), color(i), num(lx+15), num(y), esc(fmt.Sprintf("%s  %.0f%%", trunc(c, 18), vals[i]/total*100)))
		y += 20
	}
	s.WriteString("</svg>")
	return s.String()
}

// ---------- gauge ----------

func gauge(res analytics.Result, o Options) string {
	nd := dimCount(res.Columns)
	if nd >= len(res.Columns) {
		return empty("No data for this selection")
	}
	m := res.Columns[nd]
	v := 0.0
	if len(res.Rows) > 0 {
		v = toF(res.Rows[0][nd])
	}
	max := o.Max
	if max == 0 {
		if m.Format == "percent" {
			max = 100
		} else {
			max = niceMax(v * 1.25)
		}
	}
	w, h := float64(o.W), float64(o.H)
	r := math.Min(w/2-22, h-62)
	cx, cy := w/2, h-30
	frac := math.Max(0, math.Min(1, v/max))
	pt := func(f, rad float64) (float64, float64) {
		return cx + rad*math.Cos(math.Pi*(1+f)), cy + rad*math.Sin(math.Pi*(1+f))
	}
	arc := func(f0, f1 float64, c string) string {
		x0, y0 := pt(f0, r)
		x1, y1 := pt(f1, r)
		// A gauge spans at most 180 degrees, so the "large arc" flag is always 0.
		return fmt.Sprintf(`<path d="M%s,%s A%s,%s 0 0 1 %s,%s" fill="none" stroke="%s" stroke-width="16" stroke-linecap="round"/>`, num(x0), num(y0), num(r), num(r), num(x1), num(y1), c)
	}
	s := svgOpen(o, m.Label)
	s.WriteString(arc(0, .9999, "var(--line-2)"))
	if frac > .002 {
		c := "var(--bad)"
		switch {
		case frac > .7:
			c = "var(--good)"
		case frac > .4:
			c = "var(--s3)"
		}
		s.WriteString(arc(0, frac, c))
	}
	s.f(`<text x="%s" y="%s" text-anchor="middle" class="lbl" style="font-size:%spx;font-weight:700">%s</text><text x="%s" y="%s" text-anchor="middle">%s</text>`,
		num(cx), num(cy-r*.25), num(math.Max(22, r*.38)), esc(fmtF(v, m.Format)), num(cx), num(cy+16), esc(m.Label))
	s.f(`<text x="%s" y="%s" text-anchor="middle">0</text><text x="%s" y="%s" text-anchor="middle">%s</text></svg>`, num(cx-r), num(cy+16), num(cx+r), num(cy+16), esc(fmtF(max, m.Format)))
	return s.String()
}

// ---------- KPI ----------

func kpi(res analytics.Result) string {
	nd := dimCount(res.Columns)
	if nd >= len(res.Columns) || len(res.Rows) == 0 {
		return empty("No data for this selection")
	}
	m := res.Columns[nd]
	var v float64
	var prev *float64
	var spark []float64
	if nd == 0 {
		v = toF(res.Rows[0][nd])
	} else {
		for _, r := range res.Rows {
			spark = append(spark, toF(r[nd]))
		}
		if res.Partial && len(spark) > 1 { // compare complete periods only
			spark = spark[:len(spark)-1]
		}
		v = spark[len(spark)-1]
		if len(spark) > 1 {
			p := spark[len(spark)-2]
			prev = &p
		}
	}
	label := m.Label
	if res.Partial && nd > 0 {
		label += " · last full period"
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<div class="kpi"><div class="l">%s</div><div class="v">%s</div>`, esc(label), esc(fmtF(v, m.Format)))
	if prev != nil && *prev != 0 {
		ch := (v - *prev) / math.Abs(*prev) * 100
		cls, arrow := "up", "▲"
		if ch < 0 {
			cls, arrow = "down", "▼"
		}
		fmt.Fprintf(&b, `<div class="%s">%s %.1f%% vs previous</div>`, cls, arrow, math.Abs(ch))
	}
	if len(spark) > 2 {
		const W, H = 220.0, 40.0
		mx, mn := spark[0], spark[0]
		for _, y := range spark {
			mx, mn = math.Max(mx, y), math.Min(mn, y)
		}
		rg := mx - mn
		if rg == 0 {
			rg = 1
		}
		pts := make([][2]float64, len(spark))
		for i, y := range spark {
			pts[i] = [2]float64{float64(i) / float64(len(spark)-1) * W, H - 4 - (y-mn)/rg*(H-8)}
		}
		fmt.Fprintf(&b, `<svg viewBox="0 0 220 40" width="220" height="40" aria-hidden="true"><path d="%s" fill="none" stroke="var(--s1)" stroke-width="2"/></svg>`, pathD(pts))
	}
	b.WriteString("</div>")
	return b.String()
}

// ---------- heat map ----------

func heatmap(res analytics.Result, o Options) string {
	d := shape(res)
	if d.nd != 2 || len(d.series) == 0 {
		return empty("A heat map needs two group-by fields and one value.")
	}
	w, h := float64(o.W), float64(o.H)
	s := svgOpen(o, "Heat map")
	const L, T = 90.0, 22.0
	cw := (w - L - 6) / float64(len(d.series))
	rh := (h - T - 6) / float64(len(d.cats))
	mx := 1e-9
	for _, x := range d.series {
		for _, v := range x.values {
			mx = math.Max(mx, v)
		}
	}
	for j, x := range d.series {
		if cw > 28 || j%2 == 0 {
			s.f(`<text x="%s" y="14" text-anchor="middle">%s</text>`, num(L+cw*(float64(j)+.5)), esc(trunc(x.name, 10)))
		}
		for i, v := range x.values {
			s.f(`<rect x="%s" y="%s" width="%s" height="%s" rx="3" fill="var(--s1)" opacity="%.2f"><title>%s</title></rect>`,
				num(L+cw*float64(j)+1), num(T+rh*float64(i)+1), num(cw-2), num(math.Max(2, rh-2)), .08+.92*(v/mx), esc(fmt.Sprintf("%s × %s\n%s", d.cats[i], x.name, fmtF(v, x.format))))
			if cw > 44 && rh > 15 {
				s.f(`<text x="%s" y="%s" text-anchor="middle" style="fill:var(--ink);font-size:10px">%s</text>`, num(L+cw*(float64(j)+.5)), num(T+rh*(float64(i)+.5)+4), esc(tfmt(v, x.format)))
			}
		}
	}
	for i, c := range d.cats {
		s.f(`<text x="%s" y="%s" text-anchor="end">%s</text>`, num(L-6), num(T+rh*(float64(i)+.5)+4), esc(trunc(c, 14)))
	}
	s.WriteString("</svg>")
	return s.String()
}

// ---------- treemap ----------

type tmItem struct {
	name string
	v    float64
	i    int
}

func treemap(res analytics.Result, o Options) string {
	d := shape(res)
	if len(d.cats) == 0 || len(d.series) == 0 {
		return empty("No data for this selection")
	}
	var items []tmItem
	total := 0.0
	for i, c := range d.cats {
		if v := math.Max(0, d.series[0].values[i]); v > 0 {
			items = append(items, tmItem{c, v, i})
			total += v
		}
	}
	if len(items) == 0 {
		return empty("No data for this selection")
	}
	sort.SliceStable(items, func(a, b int) bool { return items[a].v > items[b].v })
	w, h := float64(o.W), float64(o.H)
	s := svgOpen(o, "Tree map")
	var lay func(list []tmItem, x, y, W, H float64)
	lay = func(list []tmItem, x, y, W, H float64) {
		if len(list) == 0 {
			return
		}
		if len(list) == 1 {
			t := list[0]
			s.f(`<g><rect x="%s" y="%s" width="%s" height="%s" rx="4" fill="%s" opacity=".85"><title>%s</title></rect>`,
				num(x+1), num(y+1), num(math.Max(0, W-2)), num(math.Max(0, H-2)), color(t.i), esc(fmt.Sprintf("%s\n%s (%.1f%%)", t.name, fmtF(t.v, d.series[0].format), t.v/total*100)))
			if W > 60 && H > 30 {
				s.f(`<text x="%s" y="%s" style="fill:#fff;font-weight:600;font-size:12px">%s</text><text x="%s" y="%s" style="fill:#fff;font-size:11px">%s</text>`,
					num(x+8), num(y+18), esc(trunc(t.name, int(W/7))), num(x+8), num(y+33), esc(fmtF(t.v, d.series[0].format)))
			}
			s.WriteString("</g>")
			return
		}
		sum := 0.0
		for _, t := range list {
			sum += t.v
		}
		acc, k := 0.0, 0
		for k < len(list)-1 && acc+list[k].v <= sum/2 {
			acc += list[k].v
			k++
		}
		if k == 0 {
			acc, k = list[0].v, 1
		}
		f := acc / sum
		if W >= H {
			lay(list[:k], x, y, W*f, H)
			lay(list[k:], x+W*f, y, W*(1-f), H)
		} else {
			lay(list[:k], x, y, W, H*f)
			lay(list[k:], x, y+H*f, W, H*(1-f))
		}
	}
	lay(items, 0, 0, w, h)
	s.WriteString("</svg>")
	return s.String()
}

// ---------- funnel ----------

func funnel(res analytics.Result, o Options) string {
	d := shape(res)
	if len(d.cats) == 0 || len(d.series) == 0 {
		return empty("No data for this selection")
	}
	type it struct {
		c string
		v float64
	}
	var items []it
	for i, c := range d.cats {
		items = append(items, it{c, math.Max(0, d.series[0].values[i])})
	}
	sort.SliceStable(items, func(a, b int) bool { return items[a].v > items[b].v })
	if len(items) > 10 {
		items = items[:10]
	}
	w, h := float64(o.W), float64(o.H)
	s := svgOpen(o, "Funnel")
	top := items[0].v
	if top == 0 {
		top = 1
	}
	rh := h / float64(len(items))
	for i, x := range items {
		bw := math.Max(4, (w-20)*x.v/top)
		s.f(`<rect x="%s" y="%s" width="%s" height="%s" rx="4" fill="%s"><title>%s</title></rect><text x="%s" y="%s" text-anchor="middle" style="fill:#fff;font-weight:600;font-size:12px">%s</text>`,
			num((w-bw)/2), num(float64(i)*rh+2), num(bw), num(rh-4), color(i), esc(fmt.Sprintf("%s\n%s (%.0f%% of top)", x.c, fmtF(x.v, d.series[0].format), x.v/top*100)),
			num(w/2), num(float64(i)*rh+rh/2+4), esc(trunc(x.c, 22)+" · "+fmtF(x.v, d.series[0].format)))
	}
	s.WriteString("</svg>")
	return s.String()
}

// ---------- scatter ----------

func scatter(res analytics.Result, o Options) string {
	nd := dimCount(res.Columns)
	ms := res.Columns[nd:]
	if len(ms) < 2 {
		return empty("A scatter plot needs two values (X and Y), and optionally a third for size.")
	}
	w, h := float64(o.W), float64(o.H)
	s := svgOpen(o, "Scatter plot")
	const L, B, T, R = 50.0, 44.0, 8.0, 16.0
	pw, ph := w-L-R, h-T-B
	n := len(res.Rows)
	xs, ys, ss := make([]float64, n), make([]float64, n), make([]float64, n)
	xm, ym, sm := 0.0, 0.0, 1e-9
	for i, r := range res.Rows {
		xs[i], ys[i] = toF(r[nd]), toF(r[nd+1])
		if len(ms) > 2 {
			ss[i] = toF(r[nd+2])
		}
		xm, ym, sm = math.Max(xm, xs[i]), math.Max(ym, ys[i]), math.Max(sm, ss[i])
	}
	xm, ym = niceMax(xm), niceMax(ym)
	for _, t := range ticks(xm, 5) {
		x := L + t/xm*pw
		s.f(`<line x1="%s" x2="%s" y1="%s" y2="%s" class="axis"/><text x="%s" y="%s" text-anchor="middle">%s</text>`, num(x), num(x), num(T), num(T+ph), num(x), num(h-26), esc(tfmt(t, ms[0].Format)))
	}
	for _, t := range ticks(ym, 5) {
		y := T + ph - t/ym*ph
		s.f(`<line x1="%s" x2="%s" y1="%s" y2="%s" class="axis"/><text x="%s" y="%s" text-anchor="end">%s</text>`, num(L), num(L+pw), num(y), num(y), num(L-6), num(y+4), esc(tfmt(t, ms[1].Format)))
	}
	s.f(`<text x="%s" y="%s" text-anchor="middle">%s</text>`, num(L+pw/2), num(h-6), esc(ms[0].Label))
	for i, r := range res.Rows {
		rad := 5.0
		if len(ms) > 2 {
			rad = 4 + 14*math.Sqrt(ss[i]/sm)
		}
		var tip strings.Builder
		for k := 0; k < nd; k++ {
			if k > 0 {
				tip.WriteString(" · ")
			}
			tip.WriteString(cell(r[k]))
		}
		if nd > 0 {
			tip.WriteString("\n")
		}
		fmt.Fprintf(&tip, "%s: %s\n%s: %s", ms[0].Label, fmtF(xs[i], ms[0].Format), ms[1].Label, fmtF(ys[i], ms[1].Format))
		if len(ms) > 2 {
			fmt.Fprintf(&tip, "\n%s: %s", ms[2].Label, fmtF(ss[i], ms[2].Format))
		}
		s.f(`<circle cx="%s" cy="%s" r="%s" fill="%s" opacity=".65" stroke="var(--panel)"><title>%s</title></circle>`, num(L+xs[i]/xm*pw), num(T+ph-ys[i]/ym*ph), num(rad), color(i), esc(tip.String()))
	}
	s.WriteString("</svg>")
	return s.String()
}

// ---------- table / pivot (HTML) ----------

func table(res analytics.Result, o Options) string {
	if len(res.Rows) == 0 {
		return empty("No data for this selection")
	}
	var b strings.Builder
	b.WriteString(`<div class="tablewrap"><table class="t"><thead><tr>`)
	for _, c := range res.Columns {
		cls := ""
		if c.Kind == analytics.KindMeasure {
			cls = ` class="num"`
		}
		fmt.Fprintf(&b, "<th%s>%s</th>", cls, esc(c.Label))
	}
	b.WriteString("</tr></thead><tbody>")
	for _, r := range res.Rows {
		b.WriteString("<tr>")
		for i, c := range res.Columns {
			if c.Kind == analytics.KindMeasure {
				fmt.Fprintf(&b, `<td class="num">%s</td>`, esc(FmtNum(r[i], c.Format)))
			} else if v := cell(r[i]); v != "" {
				fmt.Fprintf(&b, "<td>%s</td>", esc(v))
			} else {
				b.WriteString("<td>–</td>")
			}
		}
		b.WriteString("</tr>")
	}
	b.WriteString("</tbody>")
	if o.Totals {
		b.WriteString(`<tfoot><tr class="total">`)
		for i, c := range res.Columns {
			switch {
			case c.Kind == analytics.KindMeasure:
				sum := 0.0
				for _, r := range res.Rows {
					sum += toF(r[i])
				}
				fmt.Fprintf(&b, `<td class="num">%s</td>`, esc(fmtF(sum, c.Format)))
			case i == 0:
				b.WriteString("<td>Total</td>")
			default:
				b.WriteString("<td></td>")
			}
		}
		b.WriteString("</tr></tfoot>")
	}
	b.WriteString("</table></div>")
	return b.String()
}

func pivot(res analytics.Result) string {
	d := shape(res)
	if d.nd != 2 || len(d.series) == 0 {
		return empty("A pivot table needs two group-by fields and one value.")
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<div class="tablewrap"><table class="t"><thead><tr><th>%s \ %s</th>`, esc(res.Columns[0].Label), esc(res.Columns[1].Label))
	for _, s := range d.series {
		fmt.Fprintf(&b, `<th class="num">%s</th>`, esc(s.name))
	}
	b.WriteString("</tr></thead><tbody>")
	for i, c := range d.cats {
		fmt.Fprintf(&b, "<tr><td>%s</td>", esc(c))
		for _, s := range d.series {
			if s.values[i] != 0 {
				fmt.Fprintf(&b, `<td class="num">%s</td>`, esc(fmtF(s.values[i], s.format)))
			} else {
				b.WriteString(`<td class="num">–</td>`)
			}
		}
		b.WriteString("</tr>")
	}
	b.WriteString("</tbody></table></div>")
	return b.String()
}

// ---------- performance dial ----------

// Dial draws the six-driver score dial: one outer segment per driver (its
// length is that driver's score) around an inner ring showing the overall score.
func Dial(comps []analytics.Component, score float64) template.HTML {
	const W, c, R, gap = 300.0, 150.0, 120.0, 7.0
	seg := 60 - gap
	pt := func(r, a float64) (float64, float64) {
		t := (a - 90) * math.Pi / 180
		return c + r*math.Cos(t), c + r*math.Sin(t)
	}
	arc := func(r, a0, a1 float64) string {
		x0, y0 := pt(r, a0)
		x1, y1 := pt(r, a1)
		large := 0
		if a1-a0 > 180 {
			large = 1
		}
		return fmt.Sprintf("M%s,%s A%s,%s 0 %d 1 %s,%s", num(x0), num(y0), num(r), num(r), large, num(x1), num(y1))
	}
	level := func(v float64) string {
		switch {
		case v >= 75:
			return "var(--good)"
		case v >= 50:
			return "var(--s3)"
		}
		return "var(--bad)"
	}
	s := &sb{}
	s.f(`<svg class="chart" viewBox="0 0 300 300" role="img" aria-label="Performance score %d out of 100">`, int(math.Round(score)))
	for i, k := range comps {
		a0 := float64(i)*60 + gap/2
		a1 := a0 + seg
		s.f(`<path d="%s" fill="none" stroke="var(--line-2)" stroke-width="17" stroke-linecap="round"/>`, arc(R, a0, a1))
		tipTxt := k.Label + "\nno data yet"
		if k.Available {
			s.f(`<path d="%s" fill="none" stroke="%s" stroke-width="17" stroke-linecap="round" class="draw" style="--len:%d;animation-delay:%dms"/>`,
				arc(R, a0, a0+math.Max(1.5, seg*k.Score/100)), level(k.Score), 128, i*70)
			tipTxt = fmt.Sprintf("%s\n%d / 100 · %s", k.Label, int(math.Round(k.Score)), k.Value)
		}
		s.f(`<path d="%s" fill="none" stroke="transparent" stroke-width="30" style="pointer-events:stroke"><title>%s</title></path>`, arc(R, a0, a1), esc(tipTxt))
	}
	s.f(`<circle cx="150" cy="150" r="93" fill="none" stroke="var(--line-2)" stroke-width="4"/>`)
	if score > 0 {
		s.f(`<path d="%s" fill="none" stroke="var(--accent)" stroke-width="4" stroke-linecap="round" class="draw" style="--len:%d"/>`,
			arc(93, 0, math.Min(359.9, 360*score/100)), 586)
	}
	s.WriteString("</svg>")
	return template.HTML(s.String()) //nolint:gosec // numbers and escaped labels only
}
