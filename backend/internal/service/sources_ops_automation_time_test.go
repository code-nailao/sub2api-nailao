package service

import (
	"testing"
	"time"
)

func TestAutomationScheduleBoundaries(t *testing.T) {
	now := time.Date(2026, time.December, 24, 13, 0, 0, 0, time.UTC)
	at, restore, err := automationNextSchedule(AutomationSchedule{Mode: "relative", TimeZone: "UTC", AfterMinutes: 10, DurationMinutes: 60}, now)
	if err != nil || !at.Equal(now.Add(10*time.Minute)) || restore == nil || !restore.Equal(at.Add(time.Hour)) {
		t.Fatalf("unexpected relative schedule: %v %v %v", at, restore, err)
	}
	at, restore, err = automationNextSchedule(AutomationSchedule{Mode: "at", TimeZone: "America/New_York", AtLocal: "2026-12-24T09:30"}, now)
	if err != nil || !at.Equal(now.Add(90*time.Minute)) || restore != nil {
		t.Fatalf("unexpected absolute schedule: %v %v %v", at, restore, err)
	}
	for _, spec := range []AutomationSchedule{
		{Mode: "relative", TimeZone: "UTC", AfterMinutes: -1},
		{Mode: "relative", TimeZone: "UTC", AfterMinutes: 30, AtLocal: "2026-12-25T10:00"},
		{Mode: "at", TimeZone: "Local", AtLocal: "2026-12-24T09:30"},
		{Mode: "at", TimeZone: "UTC", AtLocal: "2026-12-24T12:00"},
		{Mode: "weekly", TimeZone: "UTC", Weekdays: []int{1, 1}, StartMinute: 1, EndMinute: 2},
		{Mode: "weekly", TimeZone: "UTC", Weekdays: []int{1}, StartMinute: 1, EndMinute: 1},
		{Mode: "weekly", TimeZone: "UTC", Weekdays: []int{0}, StartMinute: 1, EndMinute: 2},
	} {
		if _, _, err := automationNextSchedule(spec, now); err == nil {
			t.Fatalf("accepted invalid schedule %+v", spec)
		}
	}
}

func TestAutomationScheduleDSTAndOvernight(t *testing.T) {
	beforeGap := time.Date(2026, 3, 7, 13, 0, 0, 0, time.UTC)
	const zone = "America/New_York"
	if _, _, err := automationNextSchedule(AutomationSchedule{Mode: "at", TimeZone: zone, AtLocal: "2026-03-08T02:30"}, beforeGap); err == nil {
		t.Fatal("accepted a missing local hour")
	}
	occurrence, end, err := automationNextSchedule(AutomationSchedule{Mode: "weekly", TimeZone: zone,
		Weekdays: []int{7}, StartMinute: 2*60 + 30, EndMinute: 4 * 60}, beforeGap)
	if err != nil || !occurrence.Equal(time.Date(2026, 3, 15, 6, 30, 0, 0, time.UTC)) || end == nil || end.Sub(occurrence) != 90*time.Minute {
		t.Fatalf("weekly schedule did not skip the missing hour: %v %v %v", occurrence, end, err)
	}
	beforeFold := time.Date(2026, 10, 31, 13, 0, 0, 0, time.UTC)
	occurrence, _, err = automationNextSchedule(AutomationSchedule{Mode: "at", TimeZone: zone, AtLocal: "2026-11-01T01:30"}, beforeFold)
	if err != nil || !occurrence.Equal(time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC)) {
		t.Fatalf("ambiguous time did not use the earlier occurrence: %v %v", occurrence, err)
	}
	occurrence, end, err = automationNextSchedule(AutomationSchedule{Mode: "weekly", TimeZone: "UTC",
		Weekdays: []int{6}, StartMinute: 22 * 60, EndMinute: 2 * 60}, beforeFold)
	if err != nil || end == nil || end.Sub(occurrence) != 4*time.Hour || end.Weekday() != time.Sunday {
		t.Fatalf("weekly overnight window was not preserved: %v %v %v", occurrence, end, err)
	}
}
