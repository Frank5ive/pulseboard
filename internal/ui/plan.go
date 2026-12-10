package ui

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"pulseboard/internal/store"
)

const (
	planStartHour = 7
	planHours     = 15
	slotPx        = 46.0
)

// PlanEvent is a block positioned on a day column.
type PlanEvent struct {
	store.Event
	Top, Height float64
	TimeTxt     string
	Tall        bool
	KindClass   string
}

// Slot is a clickable 30-minute empty slot that opens the new-block form.
type Slot struct {
	Top  float64
	Href string
}

// PlanDay is one column of the week.
type PlanDay struct {
	Index      int
	Short, Num string
	Today, Sel bool
	Events     []PlanEvent
	Slots      []Slot
	NowTop     float64
	ShowNow    bool
	Href       string
}

type PlanData struct {
	Base
	RangeTxt         string
	Prev, Next, This string
	Days             []PlanDay
	Hours            []string
	Empty            bool
	NewHref          string
}

func (u *UI) plan(w http.ResponseWriter, r *http.Request) {
	now := u.db.Now()
	base := now
	if wk := r.URL.Query().Get("week"); wk != "" {
		if t, err := store.ParseTime(wk); err == nil {
			base = t
		}
	}
	mon := time.Date(base.Year(), base.Month(), base.Day()-((int(base.Weekday())+6)%7), 0, 0, 0, 0, now.Location())
	end := mon.AddDate(0, 0, 7)
	events, err := u.db.ListEvents(mon.Format(store.TimeLayout), end.Format(store.TimeLayout))
	if err != nil {
		u.serverError(w, r, err)
		return
	}
	today := now.Format("2006-01-02")
	sel := -1
	if v, err := strconv.Atoi(r.URL.Query().Get("day")); err == nil && v >= 0 && v <= 6 {
		sel = v
	}
	if sel < 0 {
		sel = 0
		for i := 0; i < 7; i++ {
			if mon.AddDate(0, 0, i).Format("2006-01-02") == today {
				sel = i
			}
		}
	}
	d := PlanData{Base: u.base(w, r, "Plan", "plan"), Empty: len(events) == 0}
	d.RangeTxt = mon.Format("Jan 2") + " – " + end.AddDate(0, 0, -1).Format("Jan 2")
	d.Prev = "/plan?week=" + mon.AddDate(0, 0, -7).Format("2006-01-02")
	d.Next = "/plan?week=" + mon.AddDate(0, 0, 7).Format("2006-01-02")
	d.This = "/plan"
	for i := 0; i < planHours; i++ {
		d.Hours = append(d.Hours, pad2(planStartHour+i)+":00")
	}
	here := "/plan?week=" + mon.Format("2006-01-02") + "&day=" + strconv.Itoa(sel)
	d.NewHref = "/plan/new?next=" + url.QueryEscape(here)
	for i := 0; i < 7; i++ {
		day := mon.AddDate(0, 0, i)
		ds := day.Format("2006-01-02")
		pd := PlanDay{Index: i, Short: day.Format("Mon"), Num: strconv.Itoa(day.Day()), Today: ds == today, Sel: i == sel,
			Href: "/plan?week=" + mon.Format("2006-01-02") + "&day=" + strconv.Itoa(i)}
		for _, ev := range events {
			if clip(ev.StartAt, 0, 10) != ds {
				continue
			}
			s, e := mustTime(ev.StartAt), mustTime(ev.EndAt)
			top := (float64(s.Hour()) + float64(s.Minute())/60 - planStartHour) * slotPx
			ht := max(24, e.Sub(s).Hours()*slotPx-2)
			pd.Events = append(pd.Events, PlanEvent{Event: ev, Top: top, Height: ht, Tall: ht > 40, KindClass: ev.Kind,
				TimeTxt: s.Format("15:04") + " – " + e.Format("15:04")})
		}
		for h := 0; h < planHours*2; h++ {
			st := time.Date(day.Year(), day.Month(), day.Day(), planStartHour+h/2, (h%2)*30, 0, 0, day.Location())
			pd.Slots = append(pd.Slots, Slot{Top: float64(h) * slotPx / 2, Href: "/plan/new?start=" + st.Format("2006-01-02T15:04") + "&next=" + url.QueryEscape(here)})
		}
		if ds == today {
			pd.ShowNow = true
			pd.NowTop = (float64(now.Hour()) + float64(now.Minute())/60 - planStartHour) * slotPx
			if pd.NowTop < 0 || pd.NowTop > planHours*slotPx {
				pd.ShowNow = false
			}
		}
		d.Days = append(d.Days, pd)
	}
	u.render(w, r, "plan", 0, d)
}

func pad2(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

type EventForm struct {
	Base
	Edit               bool
	E                  store.Event
	StartLocal, EndLoc string
	Projects           []store.Project
	Kinds              []struct{ ID, Label string }
	Error, Next        string
}

var kinds = []struct{ ID, Label string }{{"focus", "Focus"}, {"meeting", "Meeting"}, {"deadline", "Deadline"}, {"other", "Other"}}

func (u *UI) eventFormData(w http.ResponseWriter, r *http.Request, e store.Event, edit bool, errMsg, next string) EventForm {
	title := "New block"
	if edit {
		title = "Edit block"
	}
	ps, _ := u.db.ListProjects()
	f := EventForm{Base: u.base(w, r, title, "plan"), Edit: edit, E: e, Projects: ps, Kinds: kinds, Error: errMsg, Next: next}
	f.StartLocal = strings.Replace(clip(e.StartAt, 0, 16), " ", "T", 1)
	f.EndLoc = strings.Replace(clip(e.EndAt, 0, 16), " ", "T", 1)
	return f
}

func (u *UI) eventForm(w http.ResponseWriter, r *http.Request) {
	next := safeNext(r.URL.Query().Get("next"))
	if id := pathID(r); id > 0 {
		evs, _ := u.db.ListEvents("", "")
		for _, e := range evs {
			if e.ID == id {
				u.render(w, r, "eventform", 0, u.eventFormData(w, r, e, true, "", next))
				return
			}
		}
		u.notFound(w, r)
		return
	}
	start := u.db.Now().Truncate(time.Hour).Add(time.Hour)
	if s := r.URL.Query().Get("start"); s != "" {
		if t, err := store.ParseTime(s); err == nil {
			start = t
		}
	}
	e := store.Event{Kind: "focus", StartAt: store.Fmt(start), EndAt: store.Fmt(start.Add(time.Hour))}
	u.render(w, r, "eventform", 0, u.eventFormData(w, r, e, false, "", next))
}

func (u *UI) eventSave(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	e := store.Event{Title: r.FormValue("title"), Kind: r.FormValue("kind"), ProjectID: formInt(r, "project_id"), StartAt: r.FormValue("start_at"), EndAt: r.FormValue("end_at"), Done: r.FormValue("done") == "1"}
	var err error
	if id > 0 {
		_, err = u.db.UpdateEvent(id, e)
	} else {
		_, err = u.db.CreateEvent(e)
	}
	if err != nil {
		code, msg := fail(err)
		e.ID = id
		u.render(w, r, "eventform", code, u.eventFormData(w, r, e, id > 0, msg, r.FormValue("next")))
		return
	}
	redirectBack(w, r, "/plan", map[bool]string{true: "Block saved", false: "Block added"}[id > 0])
}

func (u *UI) eventDelete(w http.ResponseWriter, r *http.Request) {
	if err := u.db.DeleteEvent(pathID(r)); err != nil {
		flash(w, "Could not delete the block.", true)
	} else {
		flash(w, "Block deleted", false)
	}
	redirectBack(w, r, "/plan", "")
}
