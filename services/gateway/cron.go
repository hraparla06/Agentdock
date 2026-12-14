package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
)

type cronSchedule struct {
	location             *time.Location
	fields               [5]uint64
	allDays, allWeekdays bool
}

func parseCron(expression, timezone string) (cronSchedule, error) {
	var schedule cronSchedule
	if timezone == "" || timezone == "Local" {
		return schedule, errors.New("cron requires an explicit IANA time zone")
	}
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return schedule, fmt.Errorf("cron time zone: %w", err)
	}
	fields := strings.Fields(expression)
	if len(fields) != 5 || len(expression) > 256 {
		return schedule, errors.New("cron requires five numeric fields")
	}
	schedule.location = location
	bounds := [5][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 7}}
	for i, field := range fields {
		mask, err := parseCronField(field, bounds[i][0], bounds[i][1])
		if err != nil {
			return cronSchedule{}, fmt.Errorf("cron field %d: %w", i+1, err)
		}
		schedule.fields[i] = mask
	}
	schedule.allDays = strings.HasPrefix(fields[2], "*")
	schedule.allWeekdays = strings.HasPrefix(fields[4], "*")
	if cronHas(schedule.fields[4], 7) {
		schedule.fields[4] |= 1
	}
	return schedule, nil
}

func parseCronField(field string, min, max int) (uint64, error) {
	invalid := errors.New("invalid number, range, or step")
	var mask uint64
	for _, part := range strings.Split(field, ",") {
		value, stride, hasStep := strings.Cut(part, "/")
		step := 1
		if hasStep {
			var err error
			step, err = strconv.Atoi(stride)
			if err != nil || step < 1 || step > 60 {
				return 0, invalid
			}
		}
		lo, hi := min, max
		if value != "*" {
			start, end, ranged := strings.Cut(value, "-")
			var err error
			lo, err = strconv.Atoi(start)
			if err != nil {
				return 0, invalid
			}
			if ranged {
				hi, err = strconv.Atoi(end)
				if err != nil {
					return 0, invalid
				}
			} else if !hasStep {
				hi = lo
			}
		}
		if lo < min || hi > max || lo > hi {
			return 0, invalid
		}
		for number := lo; number <= hi; number += step {
			mask |= 1 << number
		}
	}
	return mask, nil
}

func cronHas(mask uint64, index int) bool { return mask&(1<<index) != 0 }

func (schedule cronSchedule) next(after time.Time) (time.Time, error) {
	start := after.UTC().Truncate(time.Minute).Add(time.Minute)
	limit := start.AddDate(8, 0, 0)
	// Walk absolute time so non-existent civil minutes are skipped and a
	// repeated local minute has two distinct, independently schedulable instants.
	for candidate := start; candidate.Before(limit); candidate = candidate.Add(time.Minute) {
		local := candidate.In(schedule.location)
		if !cronHas(schedule.fields[0], local.Minute()) || !cronHas(schedule.fields[1], local.Hour()) ||
			!cronHas(schedule.fields[3], int(local.Month())) {
			continue
		}
		day := cronHas(schedule.fields[2], local.Day())
		weekday := cronHas(schedule.fields[4], int(local.Weekday()))
		if (!schedule.allDays && !schedule.allWeekdays && (day || weekday)) ||
			((schedule.allDays || schedule.allWeekdays) && day && weekday) {
			return candidate, nil
		}
	}
	return time.Time{}, errors.New("cron has no occurrence in the next eight years")
}
