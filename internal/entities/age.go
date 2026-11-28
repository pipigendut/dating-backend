package entities

import "time"

const (
	// MinimumAge is how old a user must be to have an account.
	MinimumAge = 18
	// MaximumAge is the oldest plausible age; an older date of birth is a typo.
	MaximumAge = 100
)

// AgeOn is the age in whole years, on the calendar date of today, of someone
// born on the calendar date of dob. Each date is read in its own time zone. A
// birthday on February 29 counts from March 1 in years without one.
func AgeOn(dob, today time.Time) int {
	by, bm, bd := dob.Date()
	ty, tm, td := today.Date()
	age := ty - by
	if tm < bm || (tm == bm && td < bd) {
		age--
	}
	return age
}

// AgeOf is the age today of someone born on dob; 0 when it is unknown (an
// account still in onboarding, or deleted).
func AgeOf(dob *time.Time, now time.Time) int {
	if dob == nil || dob.IsZero() {
		return 0
	}
	return AgeOn(*dob, now)
}

// BornBy is the last date of birth (midnight UTC, as dates of birth are
// stored) of someone who is at least age years old on today, by AgeOn's
// rule: AgeOn(dob, today) >= age exactly when dob is not after BornBy.
func BornBy(age int, today time.Time) time.Time {
	y, m, d := today.Date()
	y -= age
	// A February 29 that year lacks means February 28: someone born on
	// March 1 is not that old until tomorrow.
	if m == time.February && d == 29 && !leap(y) {
		d = 28
	}
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func leap(y int) bool { return y%4 == 0 && (y%100 != 0 || y%400 == 0) }
