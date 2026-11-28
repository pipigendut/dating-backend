package entities

import (
	"testing"
	"time"
)

func TestAgeOn(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	cases := []struct {
		name       string
		dob, today time.Time
		want       int
	}{
		{"birthday today", day(2008, 11, 29), day(2026, 11, 29), 18},
		{"birthday tomorrow", day(2008, 11, 30), day(2026, 11, 29), 17},
		{"birthday yesterday", day(2008, 11, 28), day(2026, 11, 29), 18},
		{"birthday later in the year", day(2008, 12, 1), day(2026, 11, 29), 17},
		{"leap day, the day before March 1 in a common year", day(2008, 2, 29), day(2026, 2, 28), 17},
		{"leap day, March 1 in a common year", day(2008, 2, 29), day(2026, 3, 1), 18},
		{"leap day, on a leap day", day(2004, 2, 29), day(2024, 2, 29), 20},
		{"born today", day(2026, 11, 29), day(2026, 11, 29), 0},
	}
	for _, c := range cases {
		if got := AgeOn(c.dob, c.today); got != c.want {
			t.Errorf("%s: AgeOn(%s, %s) = %d, want %d", c.name, c.dob.Format(time.DateOnly), c.today.Format(time.DateOnly), got, c.want)
		}
	}
}

// Each date is its own calendar day: a date of birth stored at UTC midnight
// stays that day whatever the server's time zone.
func TestAgeOnReadsEachDateInItsOwnZone(t *testing.T) {
	dob := time.Date(2008, 11, 29, 0, 0, 0, 0, time.UTC)
	jakarta := time.FixedZone("WIB", 7*3600)
	today := time.Date(2026, 11, 29, 1, 0, 0, 0, jakarta) // still Nov 28 in UTC
	if got := AgeOn(dob, today); got != 18 {
		t.Fatalf("AgeOn = %d, want 18 on the server's date", got)
	}
}

// BornBy agrees with AgeOn on every day of several years, leap days included.
func TestBornByMatchesAgeOn(t *testing.T) {
	start := time.Date(2023, 1, 1, 12, 0, 0, 0, time.Local)
	for day := 0; day < 365*6; day++ {
		today := start.AddDate(0, 0, day)
		for _, age := range []int{18, 19, 35, 100} {
			cut := BornBy(age, today)
			// Every birthday around the cut-off: old enough exactly when not after it.
			for off := -3; off <= 3; off++ {
				dob := cut.AddDate(0, 0, off)
				if old, notAfter := AgeOn(dob, today) >= age, !dob.After(cut); old != notAfter {
					t.Fatalf("today %s, age %d, born %s: AgeOn says %v, BornBy %s says %v",
						today.Format("2006-01-02"), age, dob.Format("2006-01-02"), old, cut.Format("2006-01-02"), notAfter)
				}
			}
		}
	}
}

func TestAgeOf(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	dob := time.Date(2000, 6, 2, 0, 0, 0, 0, time.UTC)
	if AgeOf(nil, now) != 0 || AgeOf(&time.Time{}, now) != 0 || AgeOf(&dob, now) != 25 {
		t.Fatal("AgeOf: unknown is 0, otherwise AgeOn")
	}
}
