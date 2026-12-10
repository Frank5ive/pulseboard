package ui

import (
	"context"
	"encoding/json"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"pulseboard/internal/analytics"
	"pulseboard/internal/store"
	"pulseboard/internal/viz"
)

// VisualOpts are per-visual extras. JSON names match dashboards saved by earlier versions.
type VisualOpts struct {
	Forecast  bool `json:"forecast,omitempty"`
	Anomalies bool `json:"anomalies,omitempty"`
	Horizon   int  `json:"horizon,omitempty"`
	Totals    bool `json:"totals,omitempty"`
}

// Visual is one saved chart on a dashboard.
type Visual struct {
	ID    string          `json:"id"`
	Title string          `json:"title"`
	Type  string          `json:"type"`
	Query analytics.Query `json:"query"`
	Opts  VisualOpts      `json:"opts"`
	W     int             `json:"w"`
	H     int             `json:"h"`
}

// Spec is a dashboard's stored content.
type Spec struct {
	Visuals []Visual `json:"visuals"`
}

var sizes = []struct {
	ID, Label string
	W, H      int
}{{"S", "Small", 4, 4}, {"M", "Medium", 6, 5}, {"L", "Large", 8, 5}, {"XL", "Full width", 12, 6}}

var vidSeq atomic.Int64

func newVID() string {
	return "v" + strconv.FormatInt(time.Now().UnixMilli(), 36) + strconv.FormatInt(vidSeq.Add(1), 36)
}

func parseSpec(d store.Dashboard) Spec {
	var s Spec
	if err := json.Unmarshal([]byte(d.Spec), &s); err != nil {
		return Spec{}
	}
	return s
}

func (u *UI) saveSpec(d store.Dashboard, s Spec) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = u.db.SaveDashboard(d.ID, store.Dashboard{Name: d.Name, Spec: string(b)})
	return err
}

func defaultVisuals() []Visual {
	v := func(title, typ string, q analytics.Query, w, h int, o VisualOpts) Visual {
		return Visual{ID: newVID(), Title: title, Type: typ, Query: q, Opts: o, W: w, H: h}
	}
	sum := func(f string) analytics.Measure { return analytics.Measure{Field: f, Agg: "sum"} }
	calc := func(f string) analytics.Measure { return analytics.Measure{Field: f} }
	ms := func(m ...analytics.Measure) []analytics.Measure { return m }
	return []Visual{
		v("Tickets completed", "kpi", analytics.Query{Dataset: "tickets", Measures: ms(sum("done"))}, 3, 3, VisualOpts{}),
		v("Hours tracked per week", "kpi", analytics.Query{Dataset: "time", Dims: []string{"started_at:week"}, Measures: ms(sum("hours"))}, 3, 3, VisualOpts{}),
		v("On-time delivery", "gauge", analytics.Query{Dataset: "tickets", Measures: ms(calc("on_time_rate"))}, 3, 3, VisualOpts{}),
		v("Schedule adherence", "gauge", analytics.Query{Dataset: "schedule", Measures: ms(calc("adherence"))}, 3, 3, VisualOpts{}),
		v("Focus hours per week", "line", analytics.Query{Dataset: "time", Dims: []string{"started_at:week"}, Measures: ms(sum("hours"))}, 8, 5, VisualOpts{Forecast: true, Anomalies: true}),
		v("Tickets by status", "donut", analytics.Query{Dataset: "tickets", Dims: []string{"status"}, Measures: ms(sum("tickets"))}, 4, 5, VisualOpts{}),
		v("Hours by project", "hbar", analytics.Query{Dataset: "time", Dims: []string{"project"}, Measures: ms(sum("hours"))}, 4, 5, VisualOpts{}),
		v("Tickets created per month, by type", "stacked", analytics.Query{Dataset: "tickets", Dims: []string{"created_at:month", "type"}, Measures: ms(sum("tickets"))}, 8, 5, VisualOpts{}),
		v("When you focus: weekday × hour", "heatmap", analytics.Query{Dataset: "time", Dims: []string{"started_at:weekday", "started_at:hour"}, Measures: ms(sum("hours"))}, 12, 6, VisualOpts{}),
		v("Project scorecard", "table", analytics.Query{Dataset: "tickets", Dims: []string{"project"}, Measures: ms(sum("tickets"), sum("done"), calc("completion_rate"), calc("on_time_rate"), calc("estimate_accuracy"), sum("actual_hours"))}, 12, 5, VisualOpts{}),
		v("Estimated vs actual hours (bubble = tickets)", "scatter", analytics.Query{Dataset: "tickets", Dims: []string{"project"}, Measures: ms(sum("estimate_hours"), sum("actual_hours"), sum("tickets"))}, 6, 5, VisualOpts{}),
		v("Tickets by project and status", "pivot", analytics.Query{Dataset: "tickets", Dims: []string{"project", "status"}, Measures: ms(sum("tickets"))}, 6, 5, VisualOpts{}),
	}
}

// loadDashboards returns every dashboard, creating the default one when none exist.
func (u *UI) loadDashboards() ([]store.Dashboard, error) {
	list, err := u.db.ListDashboards()
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		b, _ := json.Marshal(Spec{Visuals: defaultVisuals()})
		d, err := u.db.SaveDashboard(0, store.Dashboard{Name: "Performance", Spec: string(b)})
		if err != nil {
			return nil, err
		}
		list = append(list, d)
	}
	return list, nil
}

// ---------- rendering a visual ----------

// dual renders a visual twice, sized for wide and compact screens. CSS shows
// one of them, which keeps text legible on phones without any JavaScript.
func dual(typ string, res analytics.Result, o viz.Options, ww, wh int) template.HTML {
	wide, compact := o, o
	wide.W, wide.H = ww, wh
	cw, ch := 420, 320
	if typ == "kpi" || typ == "gauge" {
		cw, ch = 260, 190
	}
	compact.W, compact.H = cw, ch
	return `<div class="vz-wide">` + viz.Render(typ, res, wide) + `</div><div class="vz-compact">` + viz.Render(typ, res, compact) + `</div>`
}

type runOut struct {
	HTML      template.HTML
	Insights  analytics.Insights
	HasInsite bool
	Err       string
}

func (u *UI) runVisual(ctx context.Context, typ string, q analytics.Query, o VisualOpts, ww, wh int, wantNarrative bool) runOut {
	res, err := analytics.Run(ctx, u.db.DB, q)
	if err != nil {
		return runOut{HTML: `<div class="empty-viz down">` + template.HTML(template.HTMLEscapeString(err.Error())) + `</div>`, Err: err.Error()}
	}
	vo := viz.Options{Totals: o.Totals}
	out := runOut{}
	line := typ == "line" || typ == "area"
	if wantNarrative || (line && (o.Forecast || o.Anomalies)) {
		h := 0
		if o.Forecast {
			h = o.Horizon
			if h <= 0 {
				h = 6
			}
		} else if wantNarrative {
			h = 6
		}
		if ins, err := analytics.Analyze(ctx, u.db.DB, q, h); err == nil {
			out.Insights, out.HasInsite = ins, true
			if line && o.Forecast {
				vo.Forecast = ins.Forecast
			}
			if line && o.Anomalies {
				vo.Anomalies = ins.Anomalies
			}
		}
	}
	out.HTML = dual(typ, res, vo, ww, wh)
	return out
}

// ====================== Dashboards ======================

// DashFilter is the dashboard-wide filter, carried in the URL.
type DashFilter struct {
	Range, From, To, Project string
}

func parseDashFilter(q url.Values, now time.Time) DashFilter {
	f := DashFilter{Range: q.Get("range"), From: validDate(q.Get("from")), To: validDate(q.Get("to")), Project: q.Get("project")}
	switch f.Range {
	case "7", "30", "90":
		n, _ := strconv.Atoi(f.Range)
		f.From, f.To = now.AddDate(0, 0, -(n-1)).Format("2006-01-02"), now.Format("2006-01-02")
	case "custom":
	default:
		f.Range, f.From, f.To = "all", "", ""
	}
	return f
}

func validDate(s string) string {
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.Format("2006-01-02")
	}
	return ""
}

func (f DashFilter) active() bool { return f.Range != "all" || f.Project != "" }

// apply merges the dashboard filter into a visual's query.
func (f DashFilter) apply(q analytics.Query) analytics.Query {
	out := q
	out.Filters = append([]analytics.Filter(nil), q.Filters...)
	if f.From != "" {
		out.From = f.From
	}
	if f.To != "" {
		out.To = f.To
	}
	if f.Project != "" {
		if ds, ok := analytics.DatasetByID(q.Dataset); ok {
			for _, fld := range ds.Fields {
				if fld.Name == "project" {
					out.Filters = append(out.Filters, analytics.Filter{Field: "project", Op: "eq", Values: []string{f.Project}})
				}
			}
		}
	}
	return out
}

func dashURL(id int64, f DashFilter, edit bool) string {
	v := url.Values{}
	if id > 0 {
		v.Set("dash", strconv.FormatInt(id, 10))
	}
	if f.Range != "" && f.Range != "all" {
		v.Set("range", f.Range)
	}
	if f.Range == "custom" {
		if f.From != "" {
			v.Set("from", f.From)
		}
		if f.To != "" {
			v.Set("to", f.To)
		}
	}
	if f.Project != "" {
		v.Set("project", f.Project)
	}
	if edit {
		v.Set("edit", "1")
	}
	if len(v) == 0 {
		return "/insights"
	}
	return "/insights?" + v.Encode()
}

type Preset struct {
	Label, Href string
	On          bool
}

// VisualView is a dashboard card ready to render.
type VisualView struct {
	Visual
	HTML                  template.HTML
	Tile                  bool
	First, Last           bool
	Open, Move, Size, Del string
	Sizes                 []struct{ ID, Label string }
	CurSize               string
}

type InsightsData struct {
	Base
	Dashboards  []store.Dashboard
	Current     store.Dashboard
	Presets     []Preset
	F           DashFilter
	Projects    []store.Project
	Edit        bool
	Visuals     []VisualView
	ClearHref   string
	EditHref    string
	DashPath    string
	HereNext    string
	CustomShown bool
}

func (u *UI) insights(w http.ResponseWriter, r *http.Request) {
	list, err := u.loadDashboards()
	if err != nil {
		u.serverError(w, r, err)
		return
	}
	cur := list[0]
	if id, _ := strconv.ParseInt(r.URL.Query().Get("dash"), 10, 64); id > 0 {
		for _, d := range list {
			if d.ID == id {
				cur = d
			}
		}
	}
	f := parseDashFilter(r.URL.Query(), u.db.Now())
	edit := r.URL.Query().Get("edit") == "1"
	d := InsightsData{Base: u.base(w, r, "Insights", "insights"), Dashboards: list, Current: cur, F: f, Edit: edit}
	d.Projects, _ = u.db.ListProjects()
	d.ClearHref = dashURL(cur.ID, DashFilter{Range: "all"}, edit)
	d.EditHref = dashURL(cur.ID, f, !edit)
	d.DashPath = dashURL(cur.ID, f, edit)
	d.CustomShown = f.Range == "custom"
	for _, p := range []struct{ Label, Val string }{{"All time", "all"}, {"7 days", "7"}, {"30 days", "30"}, {"90 days", "90"}, {"Custom", "custom"}} {
		pf := f
		pf.Range = p.Val
		if p.Val != "custom" {
			pf.From, pf.To = "", ""
		}
		d.Presets = append(d.Presets, Preset{p.Label, dashURL(cur.ID, pf, edit), f.Range == p.Val})
	}
	spec := parseSpec(cur)
	for i, v := range spec.Visuals {
		if v.W <= 0 {
			v.W = 6
		}
		if v.H <= 0 {
			v.H = 5
		}
		ww := map[bool]int{true: 980, false: int(float64(v.W) / 12 * 1000)}[v.W >= 12]
		wh := v.H*88 - 16 - 62
		out := u.runVisual(r.Context(), v.Type, f.apply(v.Query), v.Opts, max(ww, 360), max(wh, 120), false)
		vv := VisualView{Visual: v, HTML: out.HTML, Tile: v.W <= 4 && v.H <= 3, First: i == 0, Last: i == len(spec.Visuals)-1}
		vv.Open = exploreFromVisual(cur.ID, v)
		base := "/insights/dash/" + strconv.FormatInt(cur.ID, 10) + "/v/" + v.ID
		vv.Move, vv.Size, vv.Del = base+"/move", base+"/resize", base+"/delete"
		for _, s := range sizes {
			vv.Sizes = append(vv.Sizes, struct{ ID, Label string }{s.ID, s.Label})
			if s.W == v.W {
				vv.CurSize = s.ID
			}
		}
		d.Visuals = append(d.Visuals, vv)
	}
	u.render(w, r, "insights", 0, d)
}

func (u *UI) dashFromPath(w http.ResponseWriter, r *http.Request) (store.Dashboard, bool) {
	list, err := u.loadDashboards()
	if err == nil {
		for _, d := range list {
			if d.ID == pathID(r) {
				return d, true
			}
		}
	}
	flash(w, "That dashboard no longer exists.", true)
	http.Redirect(w, r, "/insights", http.StatusSeeOther)
	return store.Dashboard{}, false
}

type DashForm struct {
	Base
	Name, Error, Next string
	Rename            bool
	ID                int64
}

func (u *UI) dashNewForm(w http.ResponseWriter, r *http.Request) {
	u.render(w, r, "dashform", 0, DashForm{Base: u.base(w, r, "New dashboard", "insights"), Next: safeNext(r.URL.Query().Get("next"))})
}

func (u *UI) dashCreate(w http.ResponseWriter, r *http.Request) {
	d, err := u.db.SaveDashboard(0, store.Dashboard{Name: r.FormValue("name"), Spec: `{"visuals":[]}`})
	if err != nil {
		code, msg := fail(err)
		u.render(w, r, "dashform", code, DashForm{Base: u.base(w, r, "New dashboard", "insights"), Name: r.FormValue("name"), Error: msg, Next: r.FormValue("next")})
		return
	}
	flash(w, "Dashboard created", false)
	http.Redirect(w, r, "/insights?dash="+strconv.FormatInt(d.ID, 10), http.StatusSeeOther)
}

func (u *UI) dashRenameForm(w http.ResponseWriter, r *http.Request) {
	d, ok := u.dashFromPath(w, r)
	if !ok {
		return
	}
	u.render(w, r, "dashform", 0, DashForm{Base: u.base(w, r, "Rename dashboard", "insights"), Name: d.Name, Rename: true, ID: d.ID, Next: safeNext(r.URL.Query().Get("next"))})
}

func (u *UI) dashRename(w http.ResponseWriter, r *http.Request) {
	d, ok := u.dashFromPath(w, r)
	if !ok {
		return
	}
	if _, err := u.db.SaveDashboard(d.ID, store.Dashboard{Name: r.FormValue("name"), Spec: d.Spec}); err != nil {
		code, msg := fail(err)
		u.render(w, r, "dashform", code, DashForm{Base: u.base(w, r, "Rename dashboard", "insights"), Name: r.FormValue("name"), Rename: true, ID: d.ID, Error: msg, Next: r.FormValue("next")})
		return
	}
	redirectBack(w, r, "/insights?dash="+strconv.FormatInt(d.ID, 10), "Dashboard renamed")
}

func (u *UI) dashDelete(w http.ResponseWriter, r *http.Request) {
	d, ok := u.dashFromPath(w, r)
	if !ok {
		return
	}
	if list, _ := u.db.ListDashboards(); len(list) <= 1 {
		flash(w, "You need at least one dashboard.", true)
	} else if err := u.db.DeleteDashboard(d.ID); err != nil {
		flash(w, "Could not delete the dashboard.", true)
	} else {
		flash(w, "Dashboard deleted", false)
	}
	http.Redirect(w, r, "/insights", http.StatusSeeOther)
}

func (u *UI) dashReset(w http.ResponseWriter, r *http.Request) {
	d, ok := u.dashFromPath(w, r)
	if !ok {
		return
	}
	if err := u.saveSpec(d, Spec{Visuals: defaultVisuals()}); err != nil {
		flash(w, "Could not reset the dashboard.", true)
	} else {
		flash(w, "Dashboard reset to the default visuals", false)
	}
	redirectBack(w, r, "/insights?dash="+strconv.FormatInt(d.ID, 10), "")
}

func (u *UI) visualAction(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		d, ok := u.dashFromPath(w, r)
		if !ok {
			return
		}
		spec := parseSpec(d)
		vid := r.PathValue("vid")
		idx := -1
		for i, v := range spec.Visuals {
			if v.ID == vid {
				idx = i
			}
		}
		if idx < 0 {
			redirectBack(w, r, "/insights", "")
			return
		}
		switch action {
		case "move":
			j := idx + 1
			if r.FormValue("dir") == "up" {
				j = idx - 1
			}
			if j >= 0 && j < len(spec.Visuals) {
				spec.Visuals[idx], spec.Visuals[j] = spec.Visuals[j], spec.Visuals[idx]
			}
		case "resize":
			for _, s := range sizes {
				if s.ID == r.FormValue("size") {
					spec.Visuals[idx].W, spec.Visuals[idx].H = s.W, s.H
				}
			}
		case "delete":
			spec.Visuals = append(spec.Visuals[:idx], spec.Visuals[idx+1:]...)
			flash(w, "Visual removed", false)
		}
		if err := u.saveSpec(d, spec); err != nil {
			flash(w, "Could not save the dashboard.", true)
		}
		redirectBack(w, r, "/insights?dash="+strconv.FormatInt(d.ID, 10)+"&edit=1", "")
	}
}

func (u *UI) insightRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /insights", u.insights)
	mux.HandleFunc("GET /insights/dash/new", u.dashNewForm)
	mux.HandleFunc("POST /insights/dash", u.dashCreate)
	mux.HandleFunc("GET /insights/dash/{id}/rename", u.dashRenameForm)
	mux.HandleFunc("POST /insights/dash/{id}/rename", u.dashRename)
	mux.HandleFunc("POST /insights/dash/{id}/delete", u.dashDelete)
	mux.HandleFunc("POST /insights/dash/{id}/reset", u.dashReset)
	mux.HandleFunc("POST /insights/dash/{id}/v/{vid}/move", u.visualAction("move"))
	mux.HandleFunc("POST /insights/dash/{id}/v/{vid}/resize", u.visualAction("resize"))
	mux.HandleFunc("POST /insights/dash/{id}/v/{vid}/delete", u.visualAction("delete"))
	mux.HandleFunc("GET /insights/explore", u.explore)
	mux.HandleFunc("GET /insights/explore/save", u.exploreSaveForm)
	mux.HandleFunc("POST /insights/explore/save", u.exploreSave)
}

// ====================== Explore ======================

var (
	grains = []struct{ ID, Label string }{{"year", "Year"}, {"quarter", "Quarter"}, {"month", "Month"}, {"week", "Week"}, {"day", "Day"}, {"hour", "Hour of day"}, {"weekday", "Weekday"}}
	aggs   = []struct{ ID, Label string }{{"sum", "Sum"}, {"avg", "Average"}, {"min", "Min"}, {"max", "Max"}, {"count", "Count"}, {"countd", "Distinct"}}
	ops    = []struct{ ID, Label string }{{"eq", "is"}, {"neq", "is not"}, {"in", "is one of"}, {"nin", "is none of"}, {"gt", ">"}, {"gte", "≥"}, {"lt", "<"}, {"lte", "≤"}, {"contains", "contains"}, {"between", "between"}}
)

// Explore is the whole state of the visual builder; it lives in the URL.
type Explore struct {
	Dataset         string
	Dims            []string
	Measures        []analytics.Measure
	Filters         []analytics.Filter
	Type            string
	From, To        string
	SortBy, SortDir string
	Limit           int
	Opts            VisualOpts
	Title           string
	EditDash        int64
	EditVis         string
}

func validIn[T ~struct{ ID, Label string }](list []T, id string) bool {
	for _, x := range list {
		if struct{ ID, Label string }(x).ID == id {
			return true
		}
	}
	return false
}

func fieldOf(ds analytics.Dataset, name string) (analytics.Field, bool) {
	for _, f := range ds.Fields {
		if f.Name == name {
			return f, true
		}
	}
	return analytics.Field{}, false
}

// parseExplore reads and sanitises builder state; anything unknown is dropped.
func parseExplore(v url.Values) Explore {
	e := Explore{Dataset: "tickets", Type: "bar", SortDir: "desc"}
	if ds, ok := analytics.DatasetByID(v.Get("ds")); ok {
		e.Dataset = ds.ID
	}
	ds, _ := analytics.DatasetByID(e.Dataset)
	for _, d := range v["d"] {
		name, grain, _ := strings.Cut(d, ":")
		f, ok := fieldOf(ds, name)
		if !ok || f.Kind == analytics.KindMeasure {
			continue
		}
		if f.Kind == analytics.KindDate {
			if !validIn(grains, grain) {
				grain = "week"
			}
			name += ":" + grain
		}
		if len(e.Dims) < 3 {
			e.Dims = append(e.Dims, name)
		}
	}
	for _, m := range v["m"] {
		name, agg, _ := strings.Cut(m, ":")
		f, ok := fieldOf(ds, name)
		if !ok || f.Kind != analytics.KindMeasure {
			continue
		}
		if f.Calc {
			agg = ""
		} else if !validIn(aggs, agg) {
			agg = "sum"
		}
		e.Measures = append(e.Measures, analytics.Measure{Field: name, Agg: agg})
	}
	ff, fo, fv := v["ff"], v["fo"], v["fv"]
	for i := range ff {
		if _, ok := fieldOf(ds, ff[i]); !ok || i >= len(fo) || !validIn(ops, fo[i]) {
			continue
		}
		var vals []string
		if i < len(fv) {
			for _, s := range strings.Split(fv[i], ",") {
				if s = strings.TrimSpace(s); s != "" {
					vals = append(vals, s)
				}
			}
		}
		e.Filters = append(e.Filters, analytics.Filter{Field: ff[i], Op: fo[i], Values: vals})
	}
	if validIn(typesAsPairs(), v.Get("t")) {
		e.Type = v.Get("t")
	}
	e.From, e.To = validDate(v.Get("from")), validDate(v.Get("to"))
	if by, dir, ok := strings.Cut(v.Get("sort"), "|"); ok {
		if by == "dim" || (strings.HasPrefix(by, "m") && atoiOr(by[1:], -1) >= 0 && atoiOr(by[1:], -1) < len(e.Measures)) {
			e.SortBy = by
		}
		if dir == "asc" {
			e.SortDir = "asc"
		}
	}
	if n := atoiOr(v.Get("limit"), 0); n > 0 && n <= 5000 {
		e.Limit = n
	}
	e.Opts = VisualOpts{Forecast: v.Get("fc") == "1", Anomalies: v.Get("an") == "1", Totals: v.Get("tot") == "1", Horizon: 6}
	if h := atoiOr(v.Get("h"), 6); h >= 1 && h <= 60 {
		e.Opts.Horizon = h
	}
	e.Title = strings.TrimSpace(v.Get("title"))
	if a, b, ok := strings.Cut(v.Get("edit"), "."); ok {
		e.EditDash, e.EditVis = int64(atoiOr(a, 0)), b
	}
	return e
}

func typesAsPairs() []struct{ ID, Label string } {
	out := make([]struct{ ID, Label string }, len(viz.Types))
	for i, t := range viz.Types {
		out[i] = struct{ ID, Label string }{t.ID, t.Label}
	}
	return out
}

func atoiOr(s string, def int) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}

// Values encodes the state as a query string.
func (e Explore) Values() url.Values {
	v := url.Values{}
	v.Set("ds", e.Dataset)
	v.Set("t", e.Type)
	for _, d := range e.Dims {
		v.Add("d", d)
	}
	for _, m := range e.Measures {
		v.Add("m", m.Field+":"+m.Agg)
	}
	for _, f := range e.Filters {
		v.Add("ff", f.Field)
		v.Add("fo", f.Op)
		v.Add("fv", strings.Join(f.Values, ","))
	}
	if e.From != "" {
		v.Set("from", e.From)
	}
	if e.To != "" {
		v.Set("to", e.To)
	}
	if e.SortBy != "" {
		v.Set("sort", e.SortBy+"|"+e.SortDir)
	}
	if e.Limit > 0 {
		v.Set("limit", strconv.Itoa(e.Limit))
	}
	if e.Opts.Forecast {
		v.Set("fc", "1")
	}
	if e.Opts.Anomalies {
		v.Set("an", "1")
	}
	if e.Opts.Totals {
		v.Set("tot", "1")
	}
	if e.Opts.Horizon > 0 && e.Opts.Horizon != 6 {
		v.Set("h", strconv.Itoa(e.Opts.Horizon))
	}
	if e.Title != "" {
		v.Set("title", e.Title)
	}
	if e.EditVis != "" {
		v.Set("edit", strconv.FormatInt(e.EditDash, 10)+"."+e.EditVis)
	}
	return v
}

func (e Explore) URL() string { return "/insights/explore?" + e.Values().Encode() }

// clone copies slices so a variation never mutates the original.
func (e Explore) clone() Explore {
	e.Dims = append([]string(nil), e.Dims...)
	e.Measures = append([]analytics.Measure(nil), e.Measures...)
	e.Filters = append([]analytics.Filter(nil), e.Filters...)
	return e
}

func (e Explore) query() analytics.Query {
	q := analytics.Query{Dataset: e.Dataset, Dims: e.Dims, Measures: e.Measures, From: e.From, To: e.To, SortBy: e.SortBy, SortDir: e.SortDir, Limit: e.Limit}
	for _, f := range e.Filters {
		if len(f.Values) > 0 {
			q.Filters = append(q.Filters, f)
		}
	}
	return q
}

func (e Explore) empty() bool { return len(e.Dims) == 0 && len(e.Measures) == 0 }

func exploreFromVisual(dash int64, v Visual) string {
	e := Explore{Dataset: v.Query.Dataset, Dims: v.Query.Dims, Measures: v.Query.Measures, Filters: v.Query.Filters, Type: v.Type, From: v.Query.From, To: v.Query.To,
		SortBy: v.Query.SortBy, SortDir: orDefault(v.Query.SortDir, "desc"), Limit: v.Query.Limit, Opts: v.Opts, Title: v.Title, EditDash: dash, EditVis: v.ID}
	if e.Opts.Horizon == 0 {
		e.Opts.Horizon = 6
	}
	return e.URL()
}

// ---- view models ----

type FieldLink struct {
	Label, Badge, Kind, Href string
	Calc                     bool
}
type FieldGroup struct {
	Title  string
	Fields []FieldLink
}
type Opt struct {
	Value, Label string
	On           bool
}
type DimChip struct {
	Label, Remove, Name string
	Date                bool
	Grains              []Opt
}
type MeasureChip struct {
	Label, Remove, Name string
	Calc                bool
	Aggs                []Opt
}
type FilterRow struct {
	Fields, Ops []Opt
	Value       string
	Remove      string
}
type TypeLink struct {
	ID, Label, Href string
	On              bool
}
type KV struct{ K, V string }

type ExploreData struct {
	Base
	E           Explore
	Datasets    []Opt
	Groups      []FieldGroup
	Types       []TypeLink
	Dims        []DimChip
	Measures    []MeasureChip
	Filters     []FilterRow
	AddFilter   string
	SortOpts    []Opt
	Canvas      template.HTML
	Narrative   []string
	Anomalies   []analytics.Anomaly
	SQL         string
	CanForecast bool
	Err         string
	StartOver   string
	SaveHref    string
	Editing     bool
	Hidden      []KV
}

func (u *UI) explore(w http.ResponseWriter, r *http.Request) {
	e := parseExplore(r.URL.Query())
	ds, _ := analytics.DatasetByID(e.Dataset)
	d := ExploreData{Base: u.base(w, r, "Explore", "insights"), E: e}
	d.Crumb = "Insights"
	d.StartOver = "/insights/explore"
	d.Editing = e.EditVis != ""
	d.SaveHref = "/insights/explore/save?" + e.Values().Encode()
	for _, x := range analytics.Catalog() {
		d.Datasets = append(d.Datasets, Opt{x.ID, x.Label, x.ID == e.Dataset})
	}
	// field list: every click adds a field via a plain link
	for _, g := range []struct{ Title, Kind string }{{"Group by", analytics.KindDimension}, {"Dates", analytics.KindDate}, {"Values", analytics.KindMeasure}} {
		grp := FieldGroup{Title: g.Title}
		for _, f := range ds.Fields {
			if f.Kind != g.Kind {
				continue
			}
			n := e.clone()
			badge := "A"
			switch f.Kind {
			case analytics.KindMeasure:
				agg := "sum"
				if f.Calc {
					agg = ""
				}
				if !hasMeasure(n.Measures, f.Name) {
					n.Measures = append(n.Measures, analytics.Measure{Field: f.Name, Agg: agg})
				}
				badge = "#"
				if f.Calc {
					badge = "ƒ"
				}
			case analytics.KindDate:
				grain := "week"
				if len(n.Dims) > 0 {
					grain = "month"
				}
				n.Dims = append(n.Dims, f.Name+":"+grain)
				badge = "D"
			default:
				n.Dims = append(n.Dims, f.Name)
			}
			grp.Fields = append(grp.Fields, FieldLink{Label: f.Label, Badge: badge, Kind: f.Kind, Href: n.URL(), Calc: f.Calc})
		}
		d.Groups = append(d.Groups, grp)
	}
	for _, t := range viz.Types {
		n := e.clone()
		n.Type = t.ID
		d.Types = append(d.Types, TypeLink{t.ID, t.Label, n.URL(), t.ID == e.Type})
	}
	for i, dm := range e.Dims {
		name, grain, _ := strings.Cut(dm, ":")
		f, _ := fieldOf(ds, name)
		n := e.clone()
		n.Dims = append(n.Dims[:i], n.Dims[i+1:]...)
		c := DimChip{Label: f.Label, Name: dm, Remove: n.URL(), Date: f.Kind == analytics.KindDate}
		if c.Date {
			for _, g := range grains {
				c.Grains = append(c.Grains, Opt{name + ":" + g.ID, g.Label, g.ID == grain})
			}
		}
		d.Dims = append(d.Dims, c)
	}
	for i, m := range e.Measures {
		f, _ := fieldOf(ds, m.Field)
		n := e.clone()
		n.Measures = append(n.Measures[:i], n.Measures[i+1:]...)
		c := MeasureChip{Label: f.Label, Name: m.Field + ":", Calc: f.Calc, Remove: n.URL()}
		if !f.Calc {
			for _, a := range aggs {
				c.Aggs = append(c.Aggs, Opt{m.Field + ":" + a.ID, a.Label, a.ID == m.Agg})
			}
		}
		d.Measures = append(d.Measures, c)
	}
	for i, fl := range e.Filters {
		row := FilterRow{Value: strings.Join(fl.Values, ",")}
		for _, f := range ds.Fields {
			row.Fields = append(row.Fields, Opt{f.Name, f.Label, f.Name == fl.Field})
		}
		for _, o := range ops {
			row.Ops = append(row.Ops, Opt{o.ID, o.Label, o.ID == fl.Op})
		}
		n := e.clone()
		n.Filters = append(n.Filters[:i], n.Filters[i+1:]...)
		row.Remove = n.URL()
		d.Filters = append(d.Filters, row)
	}
	n := e.clone()
	n.Filters = append(n.Filters, analytics.Filter{Field: ds.Fields[0].Name, Op: "eq"})
	d.AddFilter = n.URL()
	d.SortOpts = []Opt{{"|desc", "Automatic", e.SortBy == ""}, {"dim|asc", "Group A→Z", e.SortBy == "dim" && e.SortDir == "asc"}, {"dim|desc", "Group Z→A", e.SortBy == "dim" && e.SortDir == "desc"}}
	for i := range e.Measures {
		k := "m" + strconv.Itoa(i)
		d.SortOpts = append(d.SortOpts, Opt{k + "|desc", "Value " + strconv.Itoa(i+1) + ", high first", e.SortBy == k && e.SortDir == "desc"},
			Opt{k + "|asc", "Value " + strconv.Itoa(i+1) + ", low first", e.SortBy == k && e.SortDir == "asc"})
	}
	d.CanForecast = e.Type == "line" || e.Type == "area"
	for k, vs := range e.Values() {
		if k == "t" || k == "title" || k == "edit" {
			for _, s := range vs {
				d.Hidden = append(d.Hidden, KV{k, s})
			}
		}
	}

	if e.empty() {
		d.Canvas = `<div class="empty-viz">Choose a field on the left to start. Use “Group by” fields for categories and “Values” for numbers.</div>`
	} else {
		out := u.runVisual(r.Context(), e.Type, e.query(), e.Opts, 760, 380, true)
		d.Canvas, d.Err = out.HTML, out.Err
		if out.HasInsite {
			d.Narrative = out.Insights.Narrative
			if e.Opts.Anomalies {
				d.Anomalies = out.Insights.Anomalies
			}
		}
		if q, args, _, err := analytics.Build(e.query()); err == nil {
			d.SQL = q
			_ = args
		}
	}
	u.render(w, r, "explore", 0, d)
}

func hasMeasure(ms []analytics.Measure, f string) bool {
	for _, m := range ms {
		if m.Field == f {
			return true
		}
	}
	return false
}

// ---- save to dashboard ----

type SaveForm struct {
	Base
	VTitle     string
	Dashboards []store.Dashboard
	Sel        int64
	Size       string
	Sizes      []struct {
		ID, Label string
		W, H      int
	}
	Hidden  []KV
	Editing bool
	Error   string
}

func (u *UI) saveFormData(w http.ResponseWriter, r *http.Request, v url.Values, errMsg string) (SaveForm, bool) {
	e := parseExplore(v)
	list, err := u.loadDashboards()
	if err != nil {
		u.serverError(w, r, err)
		return SaveForm{}, false
	}
	f := SaveForm{Base: u.base(w, r, "Add to dashboard", "insights"), Dashboards: list, Sel: list[0].ID, Size: "M", Sizes: sizes, Editing: e.EditVis != "", Error: errMsg}
	if f.Editing {
		f.Base.Title = "Update visual"
		for _, d := range list {
			if d.ID == e.EditDash {
				f.Sel = d.ID
			}
		}
	}
	f.VTitle = orDefault(strings.TrimSpace(v.Get("vtitle")), u.defaultTitle(e))
	if id := int64(atoiOr(v.Get("dash"), 0)); id > 0 {
		f.Sel = id
	}
	if s := v.Get("size"); validIn(sizesPairs(), s) {
		f.Size = s
	}
	for k, vs := range e.Values() {
		for _, s := range vs {
			f.Hidden = append(f.Hidden, KV{k, s})
		}
	}
	return f, true
}

func sizesPairs() []struct{ ID, Label string } {
	out := make([]struct{ ID, Label string }, len(sizes))
	for i, s := range sizes {
		out[i] = struct{ ID, Label string }{s.ID, s.Label}
	}
	return out
}

func (u *UI) defaultTitle(e Explore) string {
	if e.Title != "" {
		return e.Title
	}
	ds, _ := analytics.DatasetByID(e.Dataset)
	var ms, ds2 []string
	for _, m := range e.Measures {
		if f, ok := fieldOf(ds, m.Field); ok {
			ms = append(ms, f.Label)
		}
	}
	for _, d := range e.Dims {
		name, _, _ := strings.Cut(d, ":")
		if f, ok := fieldOf(ds, name); ok {
			ds2 = append(ds2, f.Label)
		}
	}
	t := strings.Join(ms, ", ")
	if len(ds2) > 0 {
		if t != "" {
			t += " by "
		}
		t += strings.Join(ds2, " and ")
	}
	return orDefault(t, "Untitled visual")
}

func (u *UI) exploreSaveForm(w http.ResponseWriter, r *http.Request) {
	if parseExplore(r.URL.Query()).empty() {
		flash(w, "Add a field first.", true)
		http.Redirect(w, r, "/insights/explore", http.StatusSeeOther)
		return
	}
	if f, ok := u.saveFormData(w, r, r.URL.Query(), ""); ok {
		u.render(w, r, "savevisual", 0, f)
	}
}

func (u *UI) exploreSave(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	e := parseExplore(r.PostForm)
	title := strings.TrimSpace(r.FormValue("vtitle"))
	if title == "" {
		f, ok := u.saveFormData(w, r, r.PostForm, "Give the visual a title.")
		if ok {
			u.render(w, r, "savevisual", http.StatusBadRequest, f)
		}
		return
	}
	list, _ := u.loadDashboards()
	var dash *store.Dashboard
	id := int64(atoiOr(r.FormValue("dash"), 0))
	for i := range list {
		if list[i].ID == id {
			dash = &list[i]
		}
	}
	if dash == nil || e.empty() {
		flash(w, "Could not save that visual.", true)
		http.Redirect(w, r, "/insights", http.StatusSeeOther)
		return
	}
	spec := parseSpec(*dash)
	vis := Visual{ID: newVID(), Title: title, Type: e.Type, Query: e.query(), Opts: e.Opts, W: 6, H: 5}
	for _, s := range sizes {
		if s.ID == r.FormValue("size") {
			vis.W, vis.H = s.W, s.H
		}
	}
	replaced := false
	if e.EditVis != "" && e.EditDash == dash.ID {
		for i := range spec.Visuals {
			if spec.Visuals[i].ID == e.EditVis {
				vis.ID = e.EditVis
				spec.Visuals[i], replaced = vis, true
			}
		}
	}
	if !replaced {
		spec.Visuals = append(spec.Visuals, vis)
	}
	if err := u.saveSpec(*dash, spec); err != nil {
		flash(w, "Could not save the dashboard.", true)
	} else {
		flash(w, "Saved to "+dash.Name, false)
	}
	http.Redirect(w, r, "/insights?dash="+strconv.FormatInt(dash.ID, 10), http.StatusSeeOther)
}
