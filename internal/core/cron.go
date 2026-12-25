package core

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// parseBackupCron accepts 5-field (分 时 日 月 周), 6-field (秒 … 周) and 7-field
// (秒 … 周 年) expressions. Day-of-month may be L (last day) or LW (last weekday).
func parseBackupCron(spec string) (cron.Schedule, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return nil, fmt.Errorf("empty spec string")
	}
	if strings.HasPrefix(spec, "@") {
		return cronParser.Parse(spec)
	}
	fields := strings.Fields(spec)
	yearField := "*"
	switch len(fields) {
	case 5:
		fields = append([]string{"0"}, fields...)
	case 6:
	case 7:
		yearField = fields[6]
		fields = fields[:6]
	default:
		return nil, fmt.Errorf("Cron 表达式字段数无效")
	}

	dom := fields[3]
	lastDay, lastWeekday := false, false
	switch strings.ToUpper(dom) {
	case "L":
		lastDay = true
		fields[3] = "*"
	case "LW":
		lastWeekday = true
		fields[3] = "*"
	}

	inner, err := secondParser.Parse(strings.Join(fields, " "))
	if err != nil {
		return nil, err
	}
	years, err := parseYearField(yearField)
	if err != nil {
		return nil, err
	}
	var sched cron.Schedule = inner
	if lastDay || lastWeekday {
		sched = lastDomSchedule{inner: inner, weekday: lastWeekday}
	}
	if years != nil {
		sched = yearSchedule{inner: sched, years: years}
	}
	return sched, nil
}

var secondParser = cron.NewParser(cron.Second | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

// NextRuns returns the next n execution times of a backup cron spec.
func NextRuns(spec string, n int) ([]time.Time, error) {
	if n <= 0 {
		n = 5
	}
	sched, err := parseBackupCron(spec)
	if err != nil {
		return nil, err
	}
	out := make([]time.Time, 0, n)
	t := time.Now()
	for i := 0; i < n; i++ {
		t = sched.Next(t)
		if t.IsZero() {
			break
		}
		out = append(out, t)
	}
	return out, nil
}

type lastDomSchedule struct {
	inner   cron.Schedule
	weekday bool
}

func (s lastDomSchedule) Next(t time.Time) time.Time {
	for i := 0; i < 400; i++ {
		n := s.inner.Next(t)
		if n.IsZero() {
			return n
		}
		want := lastDayOfMonth(n)
		if s.weekday {
			want = lastWeekdayOfMonth(n)
		}
		if n.Day() == want {
			return n
		}
		t = n
	}
	return time.Time{}
}

type yearSchedule struct {
	inner cron.Schedule
	years map[int]bool
}

func (s yearSchedule) Next(t time.Time) time.Time {
	for i := 0; i < 200; i++ {
		n := s.inner.Next(t)
		if n.IsZero() {
			return n
		}
		if s.years[n.Year()] {
			return n
		}
		t = time.Date(n.Year(), 12, 31, 23, 59, 59, 0, n.Location())
	}
	return time.Time{}
}

func lastDayOfMonth(t time.Time) int {
	return time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, t.Location()).Day()
}

func lastWeekdayOfMonth(t time.Time) int {
	d := time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, t.Location())
	for d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
		d = d.AddDate(0, 0, -1)
	}
	return d.Day()
}

func parseYearField(field string) (map[int]bool, error) {
	field = strings.TrimSpace(field)
	if field == "" || field == "*" || field == "?" {
		return nil, nil
	}
	years := map[int]bool{}
	now := time.Now().Year()
	for _, part := range strings.Split(field, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, fmt.Errorf("年份字段无效")
		}
		step := 1
		rangePart := part
		if i := strings.Index(part, "/"); i >= 0 {
			n, err := strconv.Atoi(part[i+1:])
			if err != nil || n <= 0 {
				return nil, fmt.Errorf("年份步长无效")
			}
			step = n
			rangePart = part[:i]
		}
		start, end := now, now+100
		switch {
		case rangePart == "*":
		case strings.Contains(rangePart, "-"):
			bits := strings.Split(rangePart, "-")
			if len(bits) != 2 {
				return nil, fmt.Errorf("年份范围无效")
			}
			var err error
			start, err = strconv.Atoi(bits[0])
			if err != nil {
				return nil, fmt.Errorf("年份无效")
			}
			end, err = strconv.Atoi(bits[1])
			if err != nil {
				return nil, fmt.Errorf("年份无效")
			}
		default:
			n, err := strconv.Atoi(rangePart)
			if err != nil {
				return nil, fmt.Errorf("年份无效")
			}
			start, end = n, n
			if step > 1 {
				end = n + 100
			}
		}
		if start < 1970 || end > 2199 || start > end {
			return nil, fmt.Errorf("年份超出范围")
		}
		for y := start; y <= end; y += step {
			years[y] = true
		}
	}
	if len(years) == 0 {
		return nil, fmt.Errorf("年份字段无效")
	}
	return years, nil
}
