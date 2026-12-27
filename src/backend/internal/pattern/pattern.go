package pattern

import (
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

type Interval struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

type Input struct {
	Name      string     `json:"name"`
	StopID    string     `json:"stop_id"`
	RouteIDs  []string   `json:"route_ids"`
	Intervals []Interval `json:"intervals"`
	Days      []int      `json:"days_of_week"`
	Active    *bool      `json:"active"`
	Lead      *int       `json:"notify_before_min"`
}

type Config struct {
	Name, StopID string
	RouteIDs     []string
	Intervals    []Interval
	DayMask      int16
	Lead         int
	Active       bool
}

type Route struct {
	ID        string `json:"route_id"`
	ShortName string `json:"short_name"`
	Available bool   `json:"available"`
}

type View struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	StopID    string     `json:"stop_id"`
	StopName  string     `json:"stop_name"`
	Routes    []Route    `json:"routes"`
	Intervals []Interval `json:"intervals"`
	Days      []int      `json:"days_of_week"`
	Lead      int        `json:"notify_before_min"`
	Active    bool       `json:"active"`
}

type ValidationError struct{ Field, Message string }

func (e *ValidationError) Error() string { return e.Message }

func Validate(in Input, replace bool) (Config, error) {
	c := Config{Name: strings.TrimSpace(in.Name), StopID: in.StopID, RouteIDs: in.RouteIDs, Intervals: append([]Interval(nil), in.Intervals...), Lead: 5}
	if utf8.RuneCountInString(c.Name) < 1 || utf8.RuneCountInString(c.Name) > 80 || strings.ContainsRune(c.Name, 0) {
		return c, &ValidationError{"name", "Name must contain 1–80 characters."}
	}
	if !ValidID(c.StopID) {
		return c, &ValidationError{"stop_id", "Select one stop."}
	}
	seen := map[string]bool{}
	for _, id := range c.RouteIDs {
		if !ValidID(id) || seen[id] {
			return c, &ValidationError{"route_ids", "Select distinct routes."}
		}
		seen[id] = true
	}
	if len(seen) == 0 {
		return c, &ValidationError{"route_ids", "Select at least one route."}
	}
	for _, day := range in.Days {
		if day < 1 || day > 7 || c.DayMask&(1<<(day-1)) != 0 {
			return c, &ValidationError{"days_of_week", "Select distinct weekdays 1–7."}
		}
		c.DayMask |= 1 << (day - 1)
	}
	if c.DayMask == 0 {
		return c, &ValidationError{"days_of_week", "Select at least one weekday."}
	}
	if len(c.Intervals) == 0 {
		return c, &ValidationError{"intervals", "Select at least one interval."}
	}
	for _, v := range c.Intervals {
		start, e1 := time.Parse("15:04", v.Start)
		end, e2 := time.Parse("15:04", v.End)
		if e1 != nil || e2 != nil || start.Format("15:04") != v.Start || end.Format("15:04") != v.End || !end.After(start) {
			return c, &ValidationError{"intervals", "Use HH:mm and an end later than start."}
		}
	}
	sort.Slice(c.Intervals, func(i, j int) bool { return c.Intervals[i].Start < c.Intervals[j].Start })
	for i := 1; i < len(c.Intervals); i++ {
		if c.Intervals[i].Start < c.Intervals[i-1].End {
			return c, &ValidationError{"intervals", "Intervals cannot overlap."}
		}
	}
	if in.Active != nil {
		c.Active = *in.Active
	} else if replace {
		return c, &ValidationError{"active", "Required for replacement."}
	}
	if in.Lead != nil {
		c.Lead = *in.Lead
	} else if replace {
		return c, &ValidationError{"notify_before_min", "Required for replacement."}
	}
	if c.Lead < 1 || c.Lead > 60 {
		return c, &ValidationError{"notify_before_min", "Lead must be 1–60 minutes."}
	}
	return c, nil
}

func ValidID(id string) bool {
	return id != "" && len(id) <= 256 && strings.TrimSpace(id) == id && !strings.ContainsAny(id, "\x00\r\n")
}

func Days(mask int16) []int {
	days := make([]int, 0, 7)
	for d := 1; d <= 7; d++ {
		if mask&(1<<(d-1)) != 0 {
			days = append(days, d)
		}
	}
	return days
}
