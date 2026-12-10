# Pulseboard

A local, offline app for managing **projects, tickets, schedules and time**, with a
QuickSight-style analytics layer that tracks how you are performing.
One Go binary, server-rendered web UI, SQLite file storage. No cloud, no CDN, no accounts.

## Run

```bash
go run ./cmd/pulseboard -seed          # -seed fills an empty DB with 90 days of demo data
# then open http://127.0.0.1:8787
```

Flags: `-addr` (loopback only; there is no login), `-data` (default `~/.local/share/pulseboard`), `-seed`, `-v`.

Build a binary: `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o dist/pulseboard ./cmd/pulseboard`.
Tests: `go test -race ./...`.
UI development: `go run ./cmd/pulseboard -dev .` reads templates and static files from disk, so edits show on reload.

## What's inside

| Area | What it does |
|---|---|
| **Overview** | Performance score (0–100) with grade, delta vs. previous period, six weighted drivers, streak, daily activity chart |
| **Projects / Tickets** | Projects, kanban board (drag between columns) and list, priorities, estimates, due dates, tags |
| **Schedule** | Weekly calendar of focus/meeting/deadline blocks; mark blocks done to feed adherence |
| **Time tracking** | One-click timer on any ticket (starting another stops the first), manual entries, daily totals |
| **Dashboards** | Saved visuals with global date/project filters, resize/reorder, editable in the explorer |
| **Explore** | Field-list + wells builder: 16 visual types, aggregations, date grains, filters, sort, top-N, calculated fields, generated SQL |
| **Insights** | Auto-narratives, anomaly detection (median/MAD), Holt-smoothing forecast with 95% band; in-progress periods are excluded from comparisons |

### Performance score

Weighted blend, re-normalised over the components that have data:
on-time delivery 25 · throughput vs previous period 20 · focus time vs daily goal 20 · estimate accuracy 15 · schedule adherence 10 · backlog health 10.
Daily focus goal defaults to 240 min (`PUT /api/settings`).

### Analytics design

Datasets (`tickets`, `time`, `schedule`) are SQL views with a **whitelisted field catalog**
(`internal/analytics/catalog.go`). The query builder never interpolates user text: fields,
aggregations, grains and operators are looked up in fixed maps and filter values are bound parameters.
Add a field or dataset by extending the view in `internal/store/store.go` and the catalog.

## How it's built

Almost everything is Go, including the parts that usually end up in the browser:

- **Pages** are `html/template` files rendered on the server (`internal/ui`).
- **Charts** are SVG generated in Go (`internal/viz`): 16 visual types, tooltips as native `<title>` elements, animation in CSS, colours from CSS variables so they follow the theme.
- **Markdown** descriptions are rendered by a safe Go renderer (`internal/md`) that escapes all text and only emits a fixed set of tags.
- **Explore** keeps its whole state in the URL, so every view is a bookmarkable link; there is no client-side state to lose.
- **JavaScript** is about 200 lines of progressive enhancement (`internal/web/static/app.js`): in-place page swaps, dialogs, drag-and-drop on the board, the live timer clock, the Ctrl+K palette and shortcuts. Every page and form also works without it.

```
cmd/pulseboard        entrypoint (loopback-only, graceful shutdown)
internal/store        schema, views, CRUD, demo seed
internal/analytics    catalog, query builder, insights, performance score
internal/viz          SVG/HTML chart renderer
internal/md           safe markdown renderer
internal/ui           page handlers and templates
internal/server       JSON API, static files, hardening middleware
internal/web/static   style.css, app.js, theme.js
```

## License

MIT. See [LICENSE](LICENSE).
