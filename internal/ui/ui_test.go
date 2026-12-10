package ui_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"pulseboard/internal/server"
	"pulseboard/internal/store"
)

type env struct {
	t      *testing.T
	ts     *httptest.Server
	client *http.Client
	db     *store.DB
}

func newEnv(t *testing.T, seed bool) *env {
	t.Helper()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if seed {
		if err := db.SeedDemo(5); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(server.New(db, slog.New(slog.NewTextHandler(io.Discard, nil))))
	t.Cleanup(ts.Close)
	jar, _ := cookiejar.New(nil)
	return &env{t: t, ts: ts, db: db, client: &http.Client{Jar: jar}}
}

func (e *env) get(path string) (int, string) {
	e.t.Helper()
	res, err := e.client.Get(e.ts.URL + path)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func (e *env) post(path string, form url.Values) (int, string, *http.Response) {
	e.t.Helper()
	res, err := e.client.PostForm(e.ts.URL+path, form)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b), res
}

func TestEveryPageRendersWithData(t *testing.T) {
	e := newEnv(t, true)
	pages := []string{
		"/today", "/today?range=7", "/today?range=90", "/projects", "/projects/new", "/tickets", "/tickets?view=list", "/tickets?project=1&q=login",
		"/tickets/new", "/tickets/1", "/time", "/time/log", "/plan", "/plan?week=2026-01-05&day=3", "/plan/new?start=2026-12-02T09:30", "/settings/goal",
		"/insights", "/insights?range=30", "/insights?range=custom&from=2026-09-01&to=2026-10-01", "/insights?edit=1", "/insights/dash/new",
		"/insights/explore", "/palette",
		"/insights/explore?ds=time&d=started_at:week&m=hours:sum&t=line&fc=1&an=1",
		"/insights/explore?ds=tickets&d=project&d=status&m=tickets:sum&t=heatmap",
		"/insights/explore?" + url.Values{"ds": {"tickets"}, "d": {"project"}, "m": {"on_time_rate:", "tickets:sum"}, "t": {"table"}, "tot": {"1"}, "ff": {"status"}, "fo": {"in"}, "fv": {"Done,To do"}, "sort": {"m0|desc"}, "limit": {"3"}}.Encode(),
	}
	for _, p := range pages {
		code, body := e.get(p)
		if code != 200 {
			t.Errorf("GET %s = %d\n%.300s", p, code, body)
			continue
		}
		if strings.Contains(body, "ZgotmplZ") {
			t.Errorf("GET %s: template sanitizer rejected a value (ZgotmplZ)", p)
		}
		if strings.Contains(body, "<no value>") || strings.Contains(body, "%!") {
			t.Errorf("GET %s: unrendered template value", p)
		}
	}
	if code, body := e.get("/does-not-exist"); code != 404 || !strings.Contains(body, "doesn't exist") {
		t.Errorf("unknown path: %d", code)
	}
	if code, _ := e.get("/"); code != 200 { // follows the redirect to /today
		t.Errorf("/ = %d", code)
	}
}

func TestPagesRenderOnEmptyDatabase(t *testing.T) {
	e := newEnv(t, false)
	for _, p := range []string{"/today", "/projects", "/tickets", "/tickets?view=list", "/time", "/plan", "/insights", "/insights/explore", "/palette"} {
		if code, body := e.get(p); code != 200 {
			t.Errorf("empty GET %s = %d\n%.300s", p, code, body)
		}
	}
	// Creating a ticket with no project redirects to the project form with an explanation.
	code, body := e.get("/tickets/new")
	if code != 200 || !strings.Contains(body, "New project") {
		t.Errorf("/tickets/new with no projects should land on the project form: %d", code)
	}
}

var flashRe = regexp.MustCompile(`class="toast[^"]*">([^<]+)<`)

func TestTicketLifecycleThroughForms(t *testing.T) {
	e := newEnv(t, false)
	if code, _, _ := e.post("/projects", url.Values{"name": {"Zeta"}, "color": {"#3a4bff"}, "status": {"active"}}); code != 200 {
		t.Fatalf("create project followed redirect = %d", code)
	}
	ps, _ := e.db.ListProjects()
	if len(ps) != 1 {
		t.Fatalf("project not created: %v", ps)
	}
	desc := "## Goal\n- [x] a\n- [ ] b\n<script>alert(1)</script>"
	code, body, _ := e.post("/tickets", url.Values{"project_id": {"1"}, "title": {"Ship <b>it</b>"}, "description": {desc}, "priority": {"3"}, "status": {"todo"}, "type": {"task"}, "estimate_min": {"60"}, "next": {"/tickets"}})
	if code != 200 || !strings.Contains(body, "Ticket created") {
		t.Fatalf("create ticket = %d, flash missing:\n%.400s", code, body)
	}
	if strings.Contains(body, "<b>it</b>") || strings.Contains(body, "<script>alert(1)") {
		t.Fatalf("user text was not escaped on the board")
	}
	if !strings.Contains(body, "1/2") {
		t.Errorf("checklist progress chip missing")
	}
	// The flash is one-shot.
	if _, again := e.get("/tickets"); strings.Contains(again, "Ticket created") {
		t.Errorf("flash message repeated on the next page")
	}
	// Edit form renders the stored markdown as a preview and keeps the raw text editable.
	_, form := e.get("/tickets/1")
	if !strings.Contains(form, `data-mode="preview"`) || !strings.Contains(form, "<h4>Goal</h4>") || strings.Contains(form, "<script>alert(1)") {
		t.Errorf("edit form markdown preview wrong:\n%.600s", form)
	}
	// Validation errors re-render the form with the message and the user's input.
	code, bad, _ := e.post("/tickets", url.Values{"project_id": {"1"}, "title": {""}, "priority": {"2"}, "status": {"todo"}, "type": {"task"}, "description": {"keep me"}})
	if code != 400 || !strings.Contains(bad, "ticket title is required") || !strings.Contains(bad, "keep me") {
		t.Errorf("validation error handling: %d\n%.400s", code, bad)
	}
	// Drag-and-drop status endpoint.
	if code, _, _ := e.post("/tickets/1/status", url.Values{"status": {"done"}}); code != 204 {
		t.Errorf("status = %d, want 204", code)
	}
	if code, _, _ := e.post("/tickets/1/status", url.Values{"status": {"bogus"}}); code != 400 {
		t.Errorf("bad status = %d, want 400", code)
	}
	tk, _ := e.db.GetTicket(1)
	if tk.Status != "done" || tk.CompletedAt == "" {
		t.Errorf("ticket not completed: %+v", tk)
	}
	// Delete.
	if _, body, _ := e.post("/tickets/1/delete", url.Values{"next": {"/tickets"}}); !strings.Contains(body, "Ticket deleted") {
		t.Errorf("delete flash missing")
	}
}

func TestTimerThroughForms(t *testing.T) {
	e := newEnv(t, false)
	e.post("/projects", url.Values{"name": {"P"}, "status": {"active"}})
	e.post("/tickets", url.Values{"project_id": {"1"}, "title": {"Work"}, "priority": {"2"}, "status": {"todo"}, "type": {"task"}})
	_, body, _ := e.post("/timer/start", url.Values{"ticket_id": {"1"}, "next": {"/tickets"}})
	if !strings.Contains(body, `class="dock"`) || !strings.Contains(body, "data-start=") || !strings.Contains(body, "Timer started") {
		t.Fatalf("dock not rendered after start:\n%.500s", body)
	}
	if !strings.Contains(body, "Stop") {
		t.Errorf("running ticket card should offer Stop")
	}
	_, body, _ = e.post("/timer/stop", url.Values{"next": {"/tickets"}})
	if !strings.Contains(body, "Logged") || !strings.Contains(body, "Nothing tracking") {
		t.Errorf("stop did not log/reset the dock")
	}
	// Manual entry validation surfaces in the form.
	code, bad, _ := e.post("/time/log", url.Values{"ticket_id": {"1"}, "started_at": {"2026-03-10T10:00"}, "ended_at": {"2026-03-10T09:00"}})
	if code != 400 || !strings.Contains(bad, "ended_at must be after started_at") {
		t.Errorf("log validation: %d", code)
	}
}

func TestOpenRedirectAndCSRF(t *testing.T) {
	e := newEnv(t, false)
	for _, next := range []string{"https://evil.example/x", "//evil.example", "/\\evil.example", "javascript:alert(1)"} {
		client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		res, err := client.PostForm(e.ts.URL+"/projects", url.Values{"name": {"X"}, "status": {"active"}, "next": {next}})
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if loc := res.Header.Get("Location"); loc != "/projects" {
			t.Errorf("next=%q redirected to %q, want /projects", next, loc)
		}
	}
	req, _ := http.NewRequest("POST", e.ts.URL+"/projects", strings.NewReader("name=evil"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "https://evil.example")
	res, _ := http.DefaultClient.Do(req)
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("cross-origin form post = %d, want 403", res.StatusCode)
	}
	ps, _ := e.db.ListProjects()
	for _, p := range ps {
		if p.Name == "evil" {
			t.Errorf("cross-origin post created a project")
		}
	}
}

func TestMarkdownPreviewEndpoint(t *testing.T) {
	e := newEnv(t, false)
	_, body, _ := e.post("/md/preview", url.Values{"text": {"**hi** <script>x</script>"}})
	if !strings.Contains(body, "<strong>hi</strong>") || strings.Contains(body, "<script>") {
		t.Errorf("preview unsafe or wrong: %s", body)
	}
	if _, body, _ = e.post("/md/preview", url.Values{"text": {"   "}}); !strings.Contains(body, "Nothing to preview") {
		t.Errorf("empty preview: %s", body)
	}
}

func TestDashboardManagement(t *testing.T) {
	e := newEnv(t, true)
	_, page := e.get("/insights")
	if !strings.Contains(page, "Focus hours per week") || strings.Count(page, `class="panel visual`) != 12 {
		t.Fatalf("default dashboard should render 12 visuals, got %d", strings.Count(page, `class="panel visual`))
	}
	if !strings.Contains(page, "<svg") || !strings.Contains(page, "vz-compact") {
		t.Errorf("charts not rendered server-side")
	}
	// New dashboard + rename + reset + visual actions.
	e.post("/insights/dash", url.Values{"name": {"Second"}})
	ds, _ := e.db.ListDashboards()
	if len(ds) != 2 {
		t.Fatalf("dashboards = %d", len(ds))
	}
	if code, _, _ := e.post("/insights/dash/1/rename", url.Values{"name": {"Renamed"}}); code != 200 {
		t.Errorf("rename = %d", code)
	}
	code, bad, _ := e.post("/insights/dash/1/rename", url.Values{"name": {" "}})
	if code != 400 || !strings.Contains(bad, "dashboard name is required") {
		t.Errorf("blank rename: %d", code)
	}
	// Save an explored visual into dashboard 2, then move and remove it.
	st := url.Values{"ds": {"tickets"}, "d": {"project"}, "m": {"tickets:sum"}, "t": {"donut"}, "vtitle": {"My donut"}, "dash": {"2"}, "size": {"M"}}
	if _, body, _ := e.post("/insights/explore/save", st); !strings.Contains(body, "Saved to Second") || !strings.Contains(body, "My donut") {
		t.Fatalf("explore save failed:\n%.400s", body)
	}
	d2, _ := e.db.ListDashboards()
	if !strings.Contains(d2[1].Spec, `"My donut"`) {
		t.Fatalf("visual not persisted: %s", d2[1].Spec)
	}
	vid := regexp.MustCompile(`"id":"([^"]+)"`).FindStringSubmatch(d2[1].Spec)[1]
	if code, _, _ := e.post("/insights/dash/2/v/"+vid+"/resize", url.Values{"size": {"XL"}}); code != 200 {
		t.Errorf("resize = %d", code)
	}
	if d, _ := e.db.ListDashboards(); !strings.Contains(d[1].Spec, `"w":12`) {
		t.Errorf("resize not persisted: %s", d[1].Spec)
	}
	if _, body, _ := e.post("/insights/dash/2/v/"+vid+"/delete", url.Values{}); !strings.Contains(body, "Visual removed") {
		t.Errorf("visual delete flash missing")
	}
	// An untitled save is rejected with a message instead of storing junk.
	st.Set("vtitle", "")
	if code, body, _ := e.post("/insights/explore/save", st); code != 400 || !strings.Contains(body, "Give the visual a title") {
		t.Errorf("untitled save: %d", code)
	}
	// The last dashboard cannot be deleted; extras can.
	e.post("/insights/dash/2/delete", url.Values{})
	if d, _ := e.db.ListDashboards(); len(d) != 1 {
		t.Errorf("dashboard delete failed")
	}
	if _, body, _ := e.post("/insights/dash/1/delete", url.Values{}); !strings.Contains(body, "at least one dashboard") {
		t.Errorf("deleting the last dashboard must be refused")
	}
}

// A dashboard saved by the earlier JavaScript version must still load.
func TestLegacyDashboardSpecStillRenders(t *testing.T) {
	e := newEnv(t, true)
	legacy := `{"visuals":[{"id":"vmx5wdof60","title":"Tickets completed","type":"kpi","query":{"filters":[],"dims":[],"measures":[{"field":"done","agg":"sum"}],"dataset":"tickets"},"opts":{},"w":3,"h":3},` +
		`{"id":"vmx5wdof64","title":"Focus hours per week","type":"line","query":{"filters":[],"dims":["started_at:week"],"measures":[{"field":"hours","agg":"sum"}],"dataset":"time"},"opts":{"forecast":true,"anomalies":true},"w":8,"h":5}]}`
	if _, err := e.db.SaveDashboard(0, store.Dashboard{Name: "Legacy", Spec: legacy}); err != nil {
		t.Fatal(err)
	}
	ds, _ := e.db.ListDashboards()
	code, body := e.get("/insights?dash=" + itoa(ds[len(ds)-1].ID))
	if code != 200 || !strings.Contains(body, "Tickets completed") || !strings.Contains(body, "Forecast:") {
		t.Fatalf("legacy dashboard: %d\n%.300s", code, body)
	}
	if strings.Contains(body, "empty-viz down") {
		t.Errorf("a legacy visual failed to run")
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestExploreStateIsSanitised(t *testing.T) {
	e := newEnv(t, true)
	// Hostile or stale parameters are dropped, not executed or reflected unescaped.
	hostile := "/insights/explore?" + url.Values{"ds": {"users"}, "d": {"project;DROP TABLE tickets"}, "m": {"tickets:sum) FROM x--"}, "t": {"<script>"},
		"ff": {"1=1"}, "fo": {";--"}, "fv": {"x"}, "sort": {"m99|asc"}, "limit": {"-5"}, "from": {"notadate"}}.Encode()
	code, body := e.get(hostile)
	if code != 200 {
		t.Fatalf("hostile explore = %d", code)
	}
	if strings.Contains(body, "<script>") || strings.Contains(body, "DROP TABLE") {
		t.Errorf("hostile input reflected unescaped")
	}
	// A valid dataset switch drops fields that belong to the old dataset.
	_, body = e.get("/insights/explore?ds=schedule&d=type&m=tickets:sum")
	if strings.Contains(body, `name="d" value="type"`) {
		t.Errorf("field from another dataset survived")
	}
	// Explore state round-trips through the URL.
	_, body = e.get("/insights/explore?ds=tickets&d=created_at:month&m=tickets:sum&t=area")
	if !strings.Contains(body, `<option value="created_at:month" selected>`) || !strings.Contains(body, `class="on" title="Area"`) {
		t.Errorf("state did not round-trip:\n%.800s", body)
	}
}

func TestStaticAssetsAndNoStore(t *testing.T) {
	e := newEnv(t, false)
	for _, p := range []string{"/static/style.css", "/static/app.js", "/static/theme.js"} {
		if code, body := e.get(p); code != 200 || len(body) < 100 {
			t.Errorf("%s = %d (%d bytes)", p, code, len(body))
		}
	}
	res, _ := http.Get(e.ts.URL + "/today")
	res.Body.Close()
	if res.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("pages must not be cached: %q", res.Header.Get("Cache-Control"))
	}
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
		t.Errorf("CSP missing: %q", csp)
	}
}

func TestPagesWorkWithoutJavaScriptMarkup(t *testing.T) {
	// The HTML itself must carry the interactions: no inline handlers (CSP-blocked) and real forms/links.
	e := newEnv(t, true)
	for _, p := range []string{"/today", "/tickets", "/plan", "/insights", "/insights/explore", "/tickets/1"} {
		_, body := e.get(p)
		if regexp.MustCompile(`\son[a-z]+="`).MatchString(body) {
			t.Errorf("%s contains inline event handlers (blocked by CSP)", p)
		}
		if strings.Contains(body, "<script>") {
			t.Errorf("%s contains an inline script", p)
		}
	}
}
