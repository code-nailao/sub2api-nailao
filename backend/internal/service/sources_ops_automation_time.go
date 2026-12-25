package service

import (
	"slices"
	"strings"
	"time"
)

const (
	automationLocalLayout     = "2006-01-02T15:04"
	automationPreviewLifetime = 10 * time.Minute
	automationMaxLead         = 180 * 24 * time.Hour
)

type AutomationSchedule struct {
	Mode            string `json:"mode"`
	TimeZone        string `json:"time_zone"`
	AtLocal         string `json:"at_local,omitempty"`
	AfterMinutes    int    `json:"after_minutes,omitempty"`
	DurationMinutes int    `json:"duration_minutes,omitempty"`
	Weekdays        []int  `json:"weekdays,omitempty"`
	StartMinute     int    `json:"start_minute,omitempty"`
	EndMinute       int    `json:"end_minute,omitempty"`
}

// Resolve a local clock reading without silently normalizing a DST gap. For
// a repeated hour the earlier occurrence is selected consistently.
func automationWallTime(wall time.Time, location *time.Location) (time.Time, bool) {
	var earliest time.Time
	for hour := -30; hour <= 30; hour += 6 {
		_, offset := wall.Add(time.Duration(hour) * time.Hour).In(location).Zone()
		candidate := wall.Add(-time.Duration(offset) * time.Second)
		if candidate.In(location).Format(automationLocalLayout) == wall.Format(automationLocalLayout) &&
			(earliest.IsZero() || candidate.Before(earliest)) {
			earliest = candidate
		}
	}
	return earliest, !earliest.IsZero()
}

func automationNextSchedule(spec AutomationSchedule, after time.Time) (time.Time, *time.Time, error) {
	var zero time.Time
	zone := strings.TrimSpace(spec.TimeZone)
	if zone == "" || zone == "Local" || zone != spec.TimeZone || len(zone) > 64 ||
		spec.DurationMinutes < 0 || spec.DurationMinutes > 30*24*60 {
		return zero, nil, errAutomationInvalid
	}
	location, err := time.LoadLocation(zone)
	if err != nil {
		return zero, nil, errAutomationInvalid
	}
	var next time.Time
	switch spec.Mode {
	case "relative":
		if spec.AfterMinutes < 1 || spec.AfterMinutes > int(automationMaxLead/time.Minute) || spec.AtLocal != "" {
			return zero, nil, errAutomationInvalid
		}
		next = after.Add(time.Duration(spec.AfterMinutes) * time.Minute)
	case "at":
		if spec.AfterMinutes != 0 {
			return zero, nil, errAutomationInvalid
		}
		wall, err := time.Parse(automationLocalLayout, spec.AtLocal)
		if err != nil || wall.Format(automationLocalLayout) != spec.AtLocal {
			return zero, nil, errAutomationInvalid
		}
		var valid bool
		next, valid = automationWallTime(wall, location)
		if !valid || !next.After(after) || next.After(after.Add(automationMaxLead)) {
			return zero, nil, errAutomationInvalid
		}
	case "weekly":
		if spec.AfterMinutes != 0 || spec.AtLocal != "" || spec.DurationMinutes != 0 ||
			spec.StartMinute < 0 || spec.StartMinute >= 1440 || spec.EndMinute < 0 || spec.EndMinute >= 1440 ||
			spec.StartMinute == spec.EndMinute || len(spec.Weekdays) == 0 || len(spec.Weekdays) > 7 {
			return zero, nil, errAutomationInvalid
		}
		seen := [8]bool{}
		for _, day := range spec.Weekdays {
			if day < 1 || day > 7 || seen[day] {
				return zero, nil, errAutomationInvalid
			}
			seen[day] = true
		}
		local := after.In(location)
		midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
		for day := 0; day <= 14; day++ {
			date := midnight.AddDate(0, 0, day)
			weekday := (int(date.Weekday())+6)%7 + 1
			if !slices.Contains(spec.Weekdays, weekday) {
				continue
			}
			endMinute := spec.EndMinute
			if endMinute < spec.StartMinute {
				endMinute += 1440
			}
			start, startOK := automationWallTime(date.Add(time.Duration(spec.StartMinute)*time.Minute), location)
			end, endOK := automationWallTime(date.Add(time.Duration(endMinute)*time.Minute), location)
			// A DST gap cancels this occurrence. Later weeks remain at the
			// configured wall clock time.
			if startOK && endOK && start.After(after) && end.After(start) {
				return start.UTC(), new(end.UTC()), nil
			}
		}
		return zero, nil, errAutomationInvalid
	default:
		return zero, nil, errAutomationInvalid
	}
	if len(spec.Weekdays) != 0 || spec.StartMinute != 0 || spec.EndMinute != 0 {
		return zero, nil, errAutomationInvalid
	}
	if spec.DurationMinutes > 0 {
		return next.UTC(), new(next.Add(time.Duration(spec.DurationMinutes) * time.Minute).UTC()), nil
	}
	return next.UTC(), nil, nil
}
