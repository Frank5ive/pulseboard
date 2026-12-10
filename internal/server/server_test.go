package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pulseboard/internal/store"
)

func newSrv(t *testing.T) *httptest.Server {
	t.Helper()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.SeedDemo(3); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(New(db, slog.New(slog.NewTextHandler(io.Discard, nil))))
	t.Cleanup(ts.Close)
	return ts
}

func do(t *testing.T, method, url string, body any, hdr map[string]string) (int, []byte) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, url, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b
}

func TestAPIFlow(t *testing.T) {
	ts := newSrv(t)

	code, b := do(t, "POST", ts.URL+"/api/projects", map[string]any{"name": "Zeta"}, nil)
	if code != 201 {
		t.Fatalf("create project: %d %s", code, b)
	}
	var p store.Project
	json.Unmarshal(b, &p)

	code, b = do(t, "POST", ts.URL+"/api/tickets", map[string]any{"project_id": p.ID, "title": "Ship it", "estimate_min": 30}, nil)
	if code != 201 {
		t.Fatalf("create ticket: %d %s", code, b)
	}
	var tk store.Ticket
	json.Unmarshal(b, &tk)

	if code, _ = do(t, "POST", ts.URL+"/api/timer/start", map[string]any{"ticket_id": tk.ID}, nil); code != 201 {
		t.Fatalf("start timer: %d", code)
	}
	if code, b = do(t, "GET", ts.URL+"/api/timer", nil, nil); code != 200 || !strings.Contains(string(b), `"running":true`) {
		t.Fatalf("timer state: %d %s", code, b)
	}
	if code, _ = do(t, "POST", ts.URL+"/api/timer/stop", nil, nil); code != 200 {
		t.Fatalf("stop timer: %d", code)
	}
	if code, _ = do(t, "POST", ts.URL+"/api/timer/stop", nil, nil); code != 404 {
		t.Fatalf("second stop should 404, got %d", code)
	}
	if code, _ = do(t, "PATCH", ts.URL+"/api/tickets/"+itoa(tk.ID)+"/status", map[string]string{"status": "done"}, nil); code != 200 {
		t.Fatalf("patch status: %d", code)
	}
	if code, _ = do(t, "PATCH", ts.URL+"/api/tickets/"+itoa(tk.ID)+"/status", map[string]string{"status": "bogus"}, nil); code != 400 {
		t.Fatalf("bad status should 400, got %d", code)
	}
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

func TestAnalyticsEndpoints(t *testing.T) {
	ts := newSrv(t)
	q := map[string]any{"dataset": "tickets", "dims": []string{"project"}, "measures": []map[string]string{{"field": "tickets", "agg": "sum"}}}
	if code, b := do(t, "POST", ts.URL+"/api/analytics/query", q, nil); code != 200 || !strings.Contains(string(b), `"rows"`) {
		t.Fatalf("query: %d %s", code, b)
	}
	q["dims"] = []string{"nope"}
	if code, _ := do(t, "POST", ts.URL+"/api/analytics/query", q, nil); code != 400 {
		t.Fatalf("bad query should 400, got %d", code)
	}
	if code, b := do(t, "GET", ts.URL+"/api/analytics/performance", nil, nil); code != 200 || !strings.Contains(string(b), `"score"`) {
		t.Fatalf("performance: %d %s", code, b)
	}
	if code, _ := do(t, "GET", ts.URL+"/api/analytics/performance?from=garbage", nil, nil); code != 400 {
		t.Fatalf("bad from should 400, got %d", code)
	}
	if code, b := do(t, "GET", ts.URL+"/api/analytics/datasets", nil, nil); code != 200 || strings.Contains(string(b), `"Expr"`) || strings.Contains(string(b), "v_tickets") {
		t.Fatalf("catalog must not leak SQL internals: %d %s", code, b)
	}
}

func TestDashboardsAndStatic(t *testing.T) {
	ts := newSrv(t)
	code, b := do(t, "POST", ts.URL+"/api/dashboards", map[string]string{"name": "D", "spec": `{"visuals":[]}`}, nil)
	if code != 201 {
		t.Fatalf("create dashboard: %d %s", code, b)
	}
	if code, _ = do(t, "POST", ts.URL+"/api/dashboards", map[string]string{"name": "D", "spec": `{not json`}, nil); code != 400 {
		t.Fatalf("invalid spec should 400, got %d", code)
	}
	if code, b = do(t, "GET", ts.URL+"/", nil, nil); code != 200 || !strings.Contains(string(b), "Pulseboard") {
		t.Fatalf("index: %d", code)
	}
}

func TestRejectsCrossOriginWrites(t *testing.T) {
	ts := newSrv(t)
	code, _ := do(t, "POST", ts.URL+"/api/projects", map[string]string{"name": "evil"}, map[string]string{"Origin": "https://evil.example"})
	if code != 403 {
		t.Fatalf("cross-origin write should be 403, got %d", code)
	}
	if code, _ = do(t, "POST", ts.URL+"/api/projects", map[string]string{"name": "ok"}, map[string]string{"Origin": ts.URL}); code != 201 {
		t.Fatalf("same-origin write should pass, got %d", code)
	}
}

func TestMalformedBody(t *testing.T) {
	ts := newSrv(t)
	req, _ := http.NewRequest("POST", ts.URL+"/api/projects", strings.NewReader("{"))
	res, _ := http.DefaultClient.Do(req)
	if res.StatusCode != 400 {
		t.Fatalf("malformed JSON should 400, got %d", res.StatusCode)
	}
}
