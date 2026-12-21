package feed

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"sort"
	"strings"
	"time"
	_ "time/tzdata"
)

type scheduleRule struct {
	Timezone     string           `json:"timezone"`
	WeekdaysOnly bool             `json:"weekdays_only"`
	Periods      []schedulePeriod `json:"periods"`
}

type schedulePeriod struct {
	Start      string      `json:"start_time"`
	End        string      `json:"end_time"`
	Multiplier json.Number `json:"multiplier"`
}

type parsedPeriod struct {
	start, end int
	multiplier *big.Rat
	label      string
}
type parsedSchedule struct {
	location *time.Location
	weekdays bool
	periods  []parsedPeriod
}

func parseSchedule(raw json.RawMessage) (*parsedSchedule, error) {
	if len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return nil, nil
	}
	var rule scheduleRule
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&rule) != nil || d.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("invalid time pricing")
	}
	if rule.Timezone == "" || rule.Timezone == "Local" || len(rule.Periods) == 0 || len(rule.Periods) > 24 {
		return nil, fmt.Errorf("invalid time pricing configuration")
	}
	location, err := time.LoadLocation(rule.Timezone)
	if err != nil {
		return nil, fmt.Errorf("invalid time pricing timezone")
	}
	out := &parsedSchedule{location: location, weekdays: rule.WeekdaysOnly}
	for _, p := range rule.Periods {
		start, err := clockSeconds(p.Start, false)
		if err != nil {
			return nil, err
		}
		end, err := clockSeconds(p.End, true)
		if err != nil {
			return nil, err
		}
		multiplier, err := number(p.Multiplier)
		if err != nil || multiplier.Cmp(big.NewRat(1, 100)) < 0 || start >= end || p.Start == p.End {
			return nil, fmt.Errorf("invalid time pricing period")
		}
		if new(big.Rat).Mul(new(big.Rat).Set(multiplier), big.NewRat(100, 1)).Denom().Cmp(big.NewInt(1)) != 0 {
			return nil, fmt.Errorf("time multiplier exceeds two decimal places")
		}
		out.periods = append(out.periods, parsedPeriod{start, end, multiplier, p.Start + "–" + p.End + " ×" + string(p.Multiplier)})
	}
	sort.Slice(out.periods, func(i, j int) bool { return out.periods[i].start < out.periods[j].start })
	for i := 1; i < len(out.periods); i++ {
		if out.periods[i].start < out.periods[i-1].end {
			return nil, fmt.Errorf("time pricing periods overlap")
		}
	}
	return out, nil
}

func clockSeconds(value string, end bool) (int, error) {
	if end && (value == "00:00" || value == "00:00:00") {
		return 86400, nil
	}
	layout := "15:04:05"
	if len(value) == 5 {
		layout = "15:04"
	}
	t, err := time.Parse(layout, value)
	if err != nil || t.Format(layout) != value {
		return 0, fmt.Errorf("invalid time pricing clock")
	}
	return t.Hour()*3600 + t.Minute()*60 + t.Second(), nil
}

func (s *parsedSchedule) multiplierAt(at time.Time) *big.Rat {
	local := at.In(s.location)
	if s.weekdays && (local.Weekday() == time.Saturday || local.Weekday() == time.Sunday) {
		return big.NewRat(1, 1)
	}
	second := local.Hour()*3600 + local.Minute()*60 + local.Second()
	for _, p := range s.periods {
		if second >= p.start && second < p.end {
			return new(big.Rat).Set(p.multiplier)
		}
	}
	return big.NewRat(1, 1)
}

func (s *parsedSchedule) note(at time.Time) string {
	days := "每日"
	if s.weekdays {
		days = "周一至周五"
	}
	labels := make([]string, len(s.periods))
	for i, p := range s.periods {
		labels[i] = p.label
	}
	multiplier := strings.TrimRight(strings.TrimRight(s.multiplierAt(at).FloatString(2), "0"), ".")
	return " 当前时段报价（" + s.location.String() + "，×" + multiplier + "）；" + days + " " + strings.Join(labels, "、") + "，其余时段 ×1。时段切换价格变化，请重新获取；更新时间随源数据刷新或实际调价边界推进。"
}

func selectedSourceHasSchedules(c Config, source *plazaResponse) bool {
	if source == nil || source.Data == nil {
		return false
	}
	for _, q := range c.Quotes {
		for _, g := range source.Data.Groups {
			if g.ID != q.GroupID {
				continue
			}
			for _, name := range q.Models {
				for _, m := range g.Models {
					if m.Name == name {
						r := bytes.TrimSpace(m.TimePricing)
						if len(r) > 0 && string(r) != "null" {
							return true
						}
					}
				}
			}
		}
	}
	return false
}

// latestChangeAfter checks real seconds only within the fresh-source window.
// Walking instants rather than reconstructing wall-clock times also handles
// repeated/skipped local times during daylight-saving transitions.
func (s *parsedSchedule) latestChangeAfter(fetchedAt, now time.Time) time.Time {
	latest := fetchedAt
	previous := s.multiplierAt(fetchedAt)
	for at := fetchedAt.Truncate(time.Second).Add(time.Second); !at.After(now); at = at.Add(time.Second) {
		current := s.multiplierAt(at)
		if current.Cmp(previous) != 0 {
			latest = at
		}
		previous = current
	}
	return latest
}

func scheduleQuoteTime(c Config, source *plazaResponse, fetchedAt, now time.Time) (time.Time, error) {
	latest := fetchedAt
	if source == nil || source.Data == nil {
		return latest, nil
	}
	wanted := make(map[int64]map[string]bool, len(c.Quotes))
	for _, q := range c.Quotes {
		// Public names may select different models from the same source group.
		models := wanted[q.GroupID]
		if models == nil {
			models = make(map[string]bool, len(q.Models))
			wanted[q.GroupID] = models
		}
		for _, name := range q.Models {
			models[name] = true
		}
	}
	for _, g := range source.Data.Groups {
		for _, m := range g.Models {
			if !wanted[g.ID][m.Name] {
				continue
			}
			s, err := parseSchedule(m.TimePricing)
			if err != nil {
				return time.Time{}, err
			}
			if s != nil {
				if changed := s.latestChangeAfter(fetchedAt, now); changed.After(latest) {
					latest = changed
				}
			}
		}
	}
	return latest, nil
}
