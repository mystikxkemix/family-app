package api

import (
	"time"

	"familyapp/internal/store"
)

// Date rules of the chores. Every time.Time here is a calendar day at
// midnight UTC (see dayOf), so adding days and months never meets a clock
// change. "Today" is the day in the household time zone (issue #3).

// dayOf returns the calendar day of an instant in a time zone.
func dayOf(instant time.Time, zone *time.Location) time.Time {
	year, month, day := instant.In(zone).Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// isoWeekday numbers the days from 1 (Monday) to 7 (Sunday).
func isoWeekday(day time.Time) int {
	return (int(day.Weekday())+6)%7 + 1
}

// weekStart returns the Monday of the week of a day.
func weekStart(day time.Time) time.Time {
	return day.AddDate(0, 0, 1-isoWeekday(day))
}

// dayInMonth returns the wanted day of a month, or the last day of a shorter
// month (31 in February gives the 28th or 29th). month may be outside 1-12.
func dayInMonth(year int, month time.Month, wanted int) time.Time {
	first := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(wanted, last)-1)
}

// firstDue is the first day from today (included) that matches a frequency.
func firstDue(every store.ChoreEvery, today time.Time) time.Time {
	switch every.Unit {
	case store.ChoreUnitWeek:
		return today.AddDate(0, 0, (every.Weekday-isoWeekday(today)+7)%7)
	case store.ChoreUnitMonth:
		if day := dayInMonth(today.Year(), today.Month(), every.MonthDay); !day.Before(today) {
			return day
		}
		return dayInMonth(today.Year(), today.Month()+1, every.MonthDay)
	default:
		return today
	}
}

// nextDue is the due date after a chore due on `due` is done on `today`.
// The result is always after today, and only one date is kept: missed turns
// never pile up.
//
//   - day: today + count days (an interval counted from the day it was done).
//   - week: the chosen weekday, count weeks after the reference week.
//   - month: the chosen day (or the last day of a short month), count months
//     after the reference month.
//
// The reference week or month is the one of today, or the one of the due date
// when it is later. So on time or late, the chore comes back count weeks or
// months after the current one; done early (the week or month before), it
// does not come back in the period that was just done.
func nextDue(every store.ChoreEvery, due, today time.Time) time.Time {
	reference := today
	if due.After(today) {
		reference = due
	}
	switch every.Unit {
	case store.ChoreUnitWeek:
		return weekStart(reference).AddDate(0, 0, 7*every.Count+every.Weekday-1)
	case store.ChoreUnitMonth:
		return dayInMonth(reference.Year(), reference.Month()+time.Month(every.Count), every.MonthDay)
	default:
		return today.AddDate(0, 0, every.Count)
	}
}
