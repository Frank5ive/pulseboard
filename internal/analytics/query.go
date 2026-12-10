package analytics

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrBadQuery is returned for any invalid visual definition.
var ErrBadQuery = errors.New("invalid query")

func bad(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrBadQuery, fmt.Sprintf(format, a...))
}

// Measure selects a field and how to aggregate it.
type Measure struct {
	Field string `json:"field"`
	Agg   string `json:"agg"` // sum|avg|min|max|count|countd (ignored for calculated fields)
}

// Filter restricts rows. Op: eq neq in nin gt gte lt lte contains between.
type Filter struct {
	Field  string   `json:"field"`
	Op     string   `json:"op"`
	Values []string `json:"values"`
}

// Query describes one visual's data.
type Query struct {
	Dataset  string    `json:"dataset"`
	Dims     []string  `json:"dims"` // "field" or "datefield:grain"
	Measures []Measure `json:"measures"`
	Filters  []Filter  `json:"filters"`
	From     string    `json:"from"`     // inclusive date (YYYY-MM-DD) on the dataset's date field
	To       string    `json:"to"`       // inclusive
	SortBy   string    `json:"sort_by"`  // "dim" | "m0".."mN"
	SortDir  string    `json:"sort_dir"` // asc | desc
	Limit    int       `json:"limit"`
}

// Column describes one result column.
type Column struct {
	Name   string `json:"name"`
	Label  string `json:"label"`
	Kind   string `json:"kind"`
	Format string `json:"format"`
}

// Result is a tabular query result.
type Result struct {
	Columns []Column `json:"columns"`
	Rows    [][]any  `json:"rows"`
	SQL     string   `json:"sql,omitempty"`
	// Partial is true when the first dimension is a date and its last bucket
	// is still in progress (so comparing it with full periods would mislead).
	Partial bool `json:"partial,omitempty"`
}

// Now is the clock used to decide whether the last date bucket is complete.
var Now = time.Now

func lastBucketPartial(cols []Column, rows [][]any) bool {
	if len(rows) == 0 || len(cols) == 0 || cols[0].Kind != KindDate {
		return false
	}
	_, grain, _ := strings.Cut(cols[0].Name, ":")
	if grain == "" {
		grain = "day"
	}
	if grain == "hour" || grain == "weekday" {
		return false
	}
	label, ok := rows[len(rows)-1][0].(string)
	if !ok {
		return false
	}
	start, err := time.ParseInLocation("2006-01-02", normLabel(label, grain), time.Local)
	if err != nil {
		return false
	}
	return step(start, grain).After(Now())
}

// Grains understood in "field:grain" dimensions.
var grains = map[string][2]string{ // select expr, order expr ("%s" = column)
	"year":    {"strftime('%%Y',%s)", ""},
	"quarter": {"strftime('%%Y',%[1]s)||'-Q'||((CAST(strftime('%%m',%[1]s) AS INTEGER)+2)/3)", ""},
	"month":   {"strftime('%%Y-%%m',%s)", ""},
	"week":    {"date(%s,'weekday 0','-6 days')", ""},
	"day":     {"strftime('%%Y-%%m-%%d',%s)", ""},
	"hour":    {"strftime('%%H:00',%s)", ""},
	"weekday": {"CASE CAST(strftime('%%w',%[1]s) AS INTEGER) WHEN 1 THEN 'Mon' WHEN 2 THEN 'Tue' WHEN 3 THEN 'Wed' WHEN 4 THEN 'Thu' WHEN 5 THEN 'Fri' WHEN 6 THEN 'Sat' ELSE 'Sun' END",
		"((CAST(strftime('%%w',%[1]s) AS INTEGER)+6)%%7)"},
}

var aggs = map[string]string{"sum": "SUM", "avg": "AVG", "min": "MIN", "max": "MAX", "count": "COUNT"}

var ops = map[string]string{"eq": "=", "neq": "!=", "gt": ">", "gte": ">=", "lt": "<", "lte": "<="}

// Build validates q and returns SQL, args and the result column metadata.
func Build(q Query) (string, []any, []Column, error) {
	ds, ok := DatasetByID(q.Dataset)
	if !ok {
		return "", nil, nil, bad("unknown dataset %q", q.Dataset)
	}
	if len(q.Measures) == 0 && len(q.Dims) == 0 {
		return "", nil, nil, bad("select at least one dimension or measure")
	}
	if len(q.Dims) > 3 {
		return "", nil, nil, bad("at most 3 dimensions")
	}
	var sel, groupBy, orderDefault []string
	var cols []Column
	var args []any

	for _, dname := range q.Dims {
		name, grain, _ := strings.Cut(dname, ":")
		f, ok := ds.field(name)
		if !ok || f.Kind == KindMeasure {
			return "", nil, nil, bad("%q is not a dimension of %s", name, ds.ID)
		}
		expr := f.Expr
		order := ""
		if f.Kind == KindDate {
			if grain == "" {
				grain = "day"
			}
			g, ok := grains[grain]
			if !ok {
				return "", nil, nil, bad("unknown date grain %q", grain)
			}
			expr = fmt.Sprintf(g[0], f.Expr)
			if g[1] != "" {
				order = fmt.Sprintf(g[1], f.Expr)
			}
		} else if grain != "" {
			return "", nil, nil, bad("grain only applies to date fields")
		}
		sel = append(sel, expr+" AS d"+itoa(len(cols)))
		groupBy = append(groupBy, expr)
		if order != "" {
			orderDefault = append(orderDefault, order)
		} else {
			orderDefault = append(orderDefault, expr)
		}
		label := f.Label
		if f.Kind == KindDate {
			label += " (" + grain + ")"
		}
		cols = append(cols, Column{Name: dname, Label: label, Kind: f.Kind, Format: "text"})
	}
	nd := len(cols)

	for i, m := range q.Measures {
		f, ok := ds.field(m.Field)
		if !ok || f.Kind != KindMeasure {
			return "", nil, nil, bad("%q is not a measure of %s", m.Field, ds.ID)
		}
		var expr, label, format string
		if f.Calc {
			expr, label, format = f.Expr, f.Label, f.Format
		} else {
			agg := m.Agg
			if agg == "" {
				agg = "sum"
			}
			switch agg {
			case "countd":
				expr = "COUNT(DISTINCT " + f.Expr + ")"
				label, format = "Distinct "+strings.ToLower(f.Label), "number"
			case "count":
				expr, label, format = "COUNT("+f.Expr+")", "Count of "+strings.ToLower(f.Label), "number"
			default:
				fn, ok := aggs[agg]
				if !ok {
					return "", nil, nil, bad("unknown aggregation %q", agg)
				}
				expr = fn + "(" + f.Expr + ")"
				label, format = strings.Title(agg)+" of "+strings.ToLower(f.Label), f.Format //nolint:staticcheck // ASCII labels only
				if agg == "sum" {
					label = f.Label
				}
				if agg == "avg" && f.Format == "number" {
					format = "decimal"
				}
			}
		}
		if f.Format == "hours" || format == "hours" || format == "decimal" {
			expr = "ROUND(" + expr + ",2)"
		}
		sel = append(sel, expr+" AS m"+itoa(i))
		cols = append(cols, Column{Name: "m" + itoa(i), Label: label, Kind: KindMeasure, Format: format})
	}

	var where []string
	dateExpr := ""
	if f, ok := ds.field(ds.DateField); ok {
		dateExpr = f.Expr
	}
	if q.From != "" {
		if dateExpr == "" {
			return "", nil, nil, bad("dataset has no date field")
		}
		where = append(where, dateExpr+" >= ?")
		args = append(args, q.From)
	}
	if q.To != "" {
		if dateExpr == "" {
			return "", nil, nil, bad("dataset has no date field")
		}
		where = append(where, dateExpr+" < date(?,'+1 day')")
		args = append(args, q.To)
	}
	for _, fl := range q.Filters {
		f, ok := ds.field(fl.Field)
		if !ok {
			return "", nil, nil, bad("unknown filter field %q", fl.Field)
		}
		if len(fl.Values) == 0 {
			continue
		}
		switch fl.Op {
		case "eq", "neq", "gt", "gte", "lt", "lte":
			where = append(where, f.Expr+" "+ops[fl.Op]+" ?")
			args = append(args, fl.Values[0])
		case "in", "nin":
			ph := strings.TrimSuffix(strings.Repeat("?,", len(fl.Values)), ",")
			not := ""
			if fl.Op == "nin" {
				not = "NOT "
			}
			where = append(where, f.Expr+" "+not+"IN ("+ph+")")
			for _, v := range fl.Values {
				args = append(args, v)
			}
		case "contains":
			where = append(where, f.Expr+" LIKE ?")
			args = append(args, "%"+fl.Values[0]+"%")
		case "between":
			if len(fl.Values) < 2 {
				return "", nil, nil, bad("between needs two values")
			}
			where = append(where, f.Expr+" BETWEEN ? AND ?")
			args = append(args, fl.Values[0], fl.Values[1])
		default:
			return "", nil, nil, bad("unknown filter op %q", fl.Op)
		}
	}

	var sb strings.Builder
	sb.WriteString("SELECT " + strings.Join(sel, ", ") + " FROM " + ds.From)
	if len(where) > 0 {
		sb.WriteString(" WHERE " + strings.Join(where, " AND "))
	}
	if len(groupBy) > 0 {
		sb.WriteString(" GROUP BY " + strings.Join(groupBy, ", "))
	}

	dir := "ASC"
	if strings.EqualFold(q.SortDir, "desc") {
		dir = "DESC"
	}
	switch {
	case strings.HasPrefix(q.SortBy, "m") && len(q.SortBy) > 1:
		idx := atoi(q.SortBy[1:])
		if idx < 0 || idx >= len(q.Measures) {
			return "", nil, nil, bad("sort_by %q out of range", q.SortBy)
		}
		sb.WriteString(" ORDER BY m" + itoa(idx) + " " + dir)
	case q.SortBy == "dim" && nd > 0:
		sb.WriteString(" ORDER BY " + strings.Join(orderDefault, " "+dir+", ") + " " + dir)
	case nd > 0:
		firstDate := cols[0].Kind == KindDate
		switch {
		case firstDate || len(q.Measures) == 0:
			sb.WriteString(" ORDER BY " + strings.Join(orderDefault, ", "))
		default:
			sb.WriteString(" ORDER BY m0 DESC")
		}
	}
	if q.Limit > 0 {
		if q.Limit > 5000 {
			q.Limit = 5000
		}
		sb.WriteString(" LIMIT " + itoa(q.Limit))
	} else if nd > 0 {
		sb.WriteString(" LIMIT 1000")
	}
	return sb.String(), args, cols, nil
}

// Run executes the query.
func Run(ctx context.Context, db *sql.DB, q Query) (Result, error) {
	query, args, cols, err := Build(q)
	if err != nil {
		return Result{}, err
	}
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return Result{}, err
	}
	defer rows.Close()
	res := Result{Columns: cols, Rows: [][]any{}, SQL: query}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return res, err
		}
		for i, v := range vals {
			if b, ok := v.([]byte); ok {
				vals[i] = string(b)
			}
		}
		res.Rows = append(res.Rows, vals)
	}
	res.Partial = lastBucketPartial(cols, res.Rows)
	return res, rows.Err()
}

func itoa(n int) string { return fmt.Sprintf("%d", n) }

func atoi(s string) int {
	n := 0
	if s == "" {
		return -1
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return -1
		}
		n = n*10 + int(c-'0')
	}
	return n
}
