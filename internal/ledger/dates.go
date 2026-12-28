package ledger

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

const dateLayout = "2006-01-02"

// ParseDate reads a calendar date typed as YYYY-MM-DD. Times play no part: a
// date is a whole day.
func ParseDate(s string) (time.Time, error) {
	t, err := time.Parse(dateLayout, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not a date written as YYYY-MM-DD", s)
	}
	return t, nil
}

// mustDate is for dates that were validated when their entry was appended.
func mustDate(s string) time.Time {
	t, _ := ParseDate(s)
	return t
}

// Day turns a wall-clock moment into its calendar date.
func Day(now time.Time) time.Time {
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}

// FormatDate writes a date as YYYY-MM-DD.
func FormatDate(t time.Time) string { return t.Format(dateLayout) }

// AddMonths counts n calendar months forward to the same day number, clamped
// to the last day of a shorter month (31 May + 9 months = 28 or 29 February).
// This is the tool's convention, stated in the README, not a rule of law.
func AddMonths(t time.Time, n int) time.Time {
	y, m := t.Year(), int(t.Month())-1+n
	y += m / 12
	m %= 12
	first := time.Date(y, time.Month(m+1), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	d := t.Day()
	if d > last {
		d = last
	}
	return time.Date(y, time.Month(m+1), d, 0, 0, 0, 0, time.UTC)
}

// DaysBetween is to minus from in whole days.
func DaysBetween(from, to time.Time) int {
	return int(to.Sub(from).Hours() / 24)
}

// ParseFY reads a financial year written 2026-27 and returns 1 April and 31 March.
func ParseFY(s string) (time.Time, time.Time, error) {
	var start, end int
	if _, err := fmt.Sscanf(strings.TrimSpace(s), "%4d-%2d", &start, &end); err != nil || len(strings.TrimSpace(s)) != 7 {
		return time.Time{}, time.Time{}, fmt.Errorf("%q is not a financial year written like 2026-27", s)
	}
	if (start+1)%100 != end || start < 2017 || start > 2100 {
		return time.Time{}, time.Time{}, fmt.Errorf("%q is not a financial year written like 2026-27", s)
	}
	return time.Date(start, time.April, 1, 0, 0, 0, 0, time.UTC), time.Date(start+1, time.March, 31, 0, 0, 0, 0, time.UTC), nil
}

func sortStrings(s []string) { sort.Strings(s) }

// Norm is how two typings of one identifier are compared: case, spaces and
// punctuation removed, so "INV-001" and "inv 001" are the same invoice.
func Norm(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}
