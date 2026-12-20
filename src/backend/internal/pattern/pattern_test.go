package pattern

import "testing"

func TestValidate(t *testing.T) {
	valid := Input{Name: "Job morning", StopID: "s1", RouteIDs: []string{"r1", "r2"}, Days: []int{1, 3}, Intervals: []Interval{{Start: "08:30", End: "09:30"}, {Start: "17:00", End: "18:00"}}}
	config, err := Validate(valid, false)
	if err != nil || config.DayMask != 5 || config.Lead != 5 || config.Active {
		t.Fatalf("config: %+v, %v", config, err)
	}
	for _, invalid := range []Input{
		{Name: "x"},
		{Name: "x", StopID: "s1", RouteIDs: []string{"r1", "r1"}, Days: []int{1}, Intervals: valid.Intervals},
		{Name: "x", StopID: "s1", RouteIDs: []string{"r1"}, Days: []int{1, 1}, Intervals: valid.Intervals},
		{Name: "x", StopID: "s1", RouteIDs: []string{"r1"}, Days: []int{1}, Intervals: []Interval{{Start: "08:30", End: "09:30"}, {Start: "09:00", End: "10:00"}}},
	} {
		if _, err := Validate(invalid, false); err == nil {
			t.Errorf("accepted invalid %+v", invalid)
		}
	}
}
