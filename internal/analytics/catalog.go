// Package analytics is a small QuickSight-style BI engine: datasets with
// typed fields, a safe query builder, forecasting, anomaly detection,
// auto-narratives and the personal performance score.
package analytics

// Field kinds.
const (
	KindDimension = "dimension"
	KindDate      = "date"
	KindMeasure   = "measure"
)

// Field is one column (or calculated measure) of a dataset.
type Field struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
	// Expr is the SQL column expression. For measures with Calc=true it is a
	// complete aggregate expression (e.g. a ratio) and no Agg can be chosen.
	Expr string `json:"-"`
	Calc bool   `json:"calculated,omitempty"`
	// Format hints the UI: number | hours | percent | text.
	Format string `json:"format"`
}

// Dataset is a SQL view plus its field catalog.
type Dataset struct {
	ID        string  `json:"id"`
	Label     string  `json:"label"`
	From      string  `json:"-"`
	DateField string  `json:"date_field"`
	Fields    []Field `json:"fields"`
}

func (d *Dataset) field(name string) (Field, bool) {
	for _, f := range d.Fields {
		if f.Name == name {
			return f, true
		}
	}
	return Field{}, false
}

func dim(name, label, expr string) Field {
	return Field{Name: name, Label: label, Kind: KindDimension, Expr: expr, Format: "text"}
}
func date(name, label, expr string) Field {
	return Field{Name: name, Label: label, Kind: KindDate, Expr: expr, Format: "text"}
}
func measure(name, label, expr, format string) Field {
	return Field{Name: name, Label: label, Kind: KindMeasure, Expr: expr, Format: format}
}
func calc(name, label, expr, format string) Field {
	return Field{Name: name, Label: label, Kind: KindMeasure, Expr: expr, Calc: true, Format: format}
}

// Catalog returns the built-in datasets.
func Catalog() []Dataset {
	return []Dataset{
		{
			ID: "tickets", Label: "Tickets", From: "v_tickets", DateField: "created_at",
			Fields: []Field{
				dim("project", "Project", "project"),
				dim("type", "Type", "type"),
				dim("priority", "Priority", "priority"),
				dim("status", "Status", "status"),
				dim("title", "Title", "title"),
				date("created_at", "Created", "created_at"),
				date("completed_at", "Completed", "completed_at"),
				date("due_at", "Due", "due_at"),
				measure("tickets", "Tickets", "tickets", "number"),
				measure("done", "Done tickets", "is_done", "number"),
				measure("overdue", "Overdue tickets", "is_overdue", "number"),
				measure("estimate_hours", "Estimated hours", "estimate_hours", "hours"),
				measure("actual_hours", "Actual hours", "actual_hours", "hours"),
				measure("lead_time_hours", "Lead time (h)", "lead_time_hours", "hours"),
				measure("cycle_time_hours", "Cycle time (h)", "cycle_time_hours", "hours"),
				calc("completion_rate", "Completion rate %", "ROUND(100.0*SUM(is_done)/COUNT(*),1)", "percent"),
				calc("on_time_rate", "On-time delivery %", "ROUND(100.0*SUM(on_time)/NULLIF(SUM(has_due_done),0),1)", "percent"),
				calc("estimate_accuracy", "Estimate accuracy %", "ROUND(100.0*(1-MIN(1.0,ABS(SUM(done_actual_hours)-SUM(done_estimate_hours))/NULLIF(SUM(done_estimate_hours),0))),1)", "percent"),
				calc("effort_ratio", "Actual / estimate", "ROUND(SUM(done_actual_hours)/NULLIF(SUM(done_estimate_hours),0),2)", "number"),
			},
		},
		{
			ID: "time", Label: "Time entries", From: "v_time", DateField: "started_at",
			Fields: []Field{
				dim("project", "Project", "project"),
				dim("ticket", "Ticket", "ticket"),
				dim("type", "Ticket type", "type"),
				date("started_at", "Started", "started_at"),
				measure("sessions", "Sessions", "sessions", "number"),
				measure("hours", "Hours", "hours", "hours"),
				measure("minutes", "Minutes", "minutes", "number"),
				calc("avg_session_min", "Avg session (min)", "ROUND(AVG(minutes),1)", "number"),
			},
		},
		{
			ID: "schedule", Label: "Schedule", From: "v_schedule", DateField: "start_at",
			Fields: []Field{
				dim("kind", "Kind", "kind"),
				dim("project", "Project", "project"),
				dim("title", "Title", "title"),
				date("start_at", "Start", "start_at"),
				measure("events", "Events", "events", "number"),
				measure("completed", "Completed events", "completed", "number"),
				measure("missed", "Missed events", "missed", "number"),
				measure("planned_hours", "Planned hours", "planned_hours", "hours"),
				calc("adherence", "Schedule adherence %", "ROUND(100.0*SUM(completed)/NULLIF(SUM(completed)+SUM(missed),0),1)", "percent"),
			},
		},
	}
}

// DatasetByID looks a dataset up.
func DatasetByID(id string) (Dataset, bool) {
	for _, d := range Catalog() {
		if d.ID == id {
			return d, true
		}
	}
	return Dataset{}, false
}
