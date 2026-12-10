package ui

import (
	"html/template"
	"io/fs"
	"os"
)

func dirFS(dir string) fs.FS { return os.DirFS(dir) }

// iconPaths are static SVG fragments on a 24px grid (stroke style). They are
// constants in this file, never user data.
var iconPaths = map[string]string{
	"today":    `<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3.5 2"/>`,
	"projects": `<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>`,
	"tickets":  `<rect x="4" y="4" width="16" height="16" rx="4"/><path d="M8.5 12.5l2.5 2.5 4.5-5.5"/>`,
	"plan":     `<rect x="3" y="5" width="18" height="16" rx="4"/><path d="M3 10h18M8 3v4M16 3v4"/>`,
	"time":     `<circle cx="12" cy="13.5" r="7.5"/><path d="M12 9.5v4l2.5 1.5M9.5 2.5h5"/>`,
	"insights": `<path d="M4 20V11M10 20V4M16 20v-8M21 20H3"/>`,
	"search":   `<circle cx="11" cy="11" r="7"/><path d="M20 20l-3.5-3.5"/>`,
	"plus":     `<path d="M12 5v14M5 12h14"/>`,
	"play":     `<path d="M8 5.5v13l11-6.5z" fill="currentColor"/>`,
	"stop":     `<rect x="6.5" y="6.5" width="11" height="11" rx="2.5" fill="currentColor"/>`,
	"moon":     `<path d="M20 14.5A8 8 0 0 1 9.5 4 8 8 0 1 0 20 14.5z"/>`,
	"sun":      `<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M2 12h2M20 12h2M5 5l1.5 1.5M17.5 17.5L19 19M5 19l1.5-1.5M17.5 6.5L19 5"/>`,
	"x":        `<path d="M6 6l12 12M18 6L6 18"/>`,
	"edit":     `<path d="M4 20h4L19.5 8.5a2 2 0 0 0 0-3l-1-1a2 2 0 0 0-3 0L4 16z"/>`,
	"more":     `<circle cx="5" cy="12" r="1.2" fill="currentColor"/><circle cx="12" cy="12" r="1.2" fill="currentColor"/><circle cx="19" cy="12" r="1.2" fill="currentColor"/>`,
	"left":     `<path d="M15 5l-7 7 7 7"/>`,
	"right":    `<path d="M9 5l7 7-7 7"/>`,
	"up":       `<path d="M5 15l7-7 7 7"/>`,
	"down":     `<path d="M5 9l7 7 7-7"/>`,
	"board":    `<rect x="3" y="4" width="5" height="16" rx="1.5"/><rect x="10" y="4" width="5" height="10" rx="1.5"/><rect x="17" y="4" width="4" height="13" rx="1.5"/>`,
	"list":     `<path d="M8 6h12M8 12h12M8 18h12M4 6h.01M4 12h.01M4 18h.01"/>`,
	"trash":    `<path d="M4 7h16M10 11v6M14 11v6M6 7l1 12a2 2 0 0 0 2 2h6a2 2 0 0 0 2-2l1-12M9 7V4h6v3"/>`,
	"open":     `<path d="M14 4h6v6M20 4l-9 9M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5"/>`,
	"filter":   `<path d="M4 5h16l-6 8v6l-4-2v-4z"/>`,
	// visual types
	"kpi":     `<path d="M5 9l2-2v10M12 8.5h4a2 2 0 0 1 0 4h-3a2 2 0 0 0 0 4h4"/>`,
	"gauge":   `<path d="M4 17a8 8 0 0 1 16 0"/><path d="M12 17l4-5"/>`,
	"bar":     `<path d="M6 20v-8M12 20V5M18 20v-11"/>`,
	"hbar":    `<path d="M4 6h10M4 12h16M4 18h7"/>`,
	"stacked": `<rect x="5" y="4" width="5" height="16" rx="1"/><rect x="14" y="9" width="5" height="11" rx="1"/><path d="M5 12h5M14 15h5"/>`,
	"line":    `<path d="M3 17l5-6 4 3 8-9"/>`,
	"area":    `<path d="M3 18l5-7 4 3 8-8v12z" fill="currentColor" fill-opacity=".18"/><path d="M3 18l5-7 4 3 8-8"/>`,
	"combo":   `<path d="M6 20v-7M12 20v-5M18 20v-9"/><path d="M4 8l5-3 5 3 6-4"/>`,
	"pie":     `<circle cx="12" cy="12" r="8.5"/><path d="M12 12V3.5M12 12l7 4.5"/>`,
	"donut":   `<circle cx="12" cy="12" r="8.5"/><circle cx="12" cy="12" r="3.5"/>`,
	"scatter": `<circle cx="7" cy="16" r="1.6"/><circle cx="12" cy="9" r="1.6"/><circle cx="17" cy="14" r="1.6"/><circle cx="18" cy="6" r="1.6"/><path d="M3 3v18h18" opacity=".5"/>`,
	"heatmap": `<rect x="4" y="4" width="7" height="7" rx="1.5"/><rect x="13" y="4" width="7" height="7" rx="1.5" fill="currentColor" fill-opacity=".3"/><rect x="4" y="13" width="7" height="7" rx="1.5" fill="currentColor" fill-opacity=".3"/><rect x="13" y="13" width="7" height="7" rx="1.5" fill="currentColor" fill-opacity=".6"/>`,
	"treemap": `<rect x="3" y="4" width="11" height="16" rx="1.5"/><rect x="16" y="4" width="5" height="7" rx="1.5"/><rect x="16" y="13" width="5" height="7" rx="1.5"/>`,
	"funnel":  `<path d="M3 5h18l-5 6v8l-4-2v-6z"/>`,
	"table":   `<rect x="3" y="4" width="18" height="16" rx="3"/><path d="M3 10h18M9 10v10"/>`,
	"pivot":   `<rect x="3" y="4" width="18" height="16" rx="3"/><path d="M3 10h18M9 4v16"/><path d="M12 14h6" opacity=".6"/>`,
}

func icon(name string) template.HTML {
	return template.HTML(`<svg viewBox="0 0 24 24" class="i" aria-hidden="true">` + iconPaths[name] + `</svg>`) //nolint:gosec // static table above
}
