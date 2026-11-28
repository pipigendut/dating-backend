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
