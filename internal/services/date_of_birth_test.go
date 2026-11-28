package services

import (
	"errors"
	"testing"
	"time"
)

func TestCheckDateOfBirth(t *testing.T) {
	now := time.Date(2026, 11, 29, 15, 0, 0, 0, time.Local)
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	cases := []struct {
		name string
		dob  time.Time
		want error
	}{
		{"18 today", day(2008, 11, 29), nil},
		{"18 tomorrow", day(2008, 11, 30), ErrUnderage},
		{"well over 18", day(1990, 5, 1), nil},
		{"a child", day(2015, 1, 1), ErrUnderage},
		{"tomorrow", day(2026, 11, 30), ErrInvalidDateOfBirth},
		{"100", day(1926, 11, 29), nil},
		{"101 today", day(1925, 11, 29), ErrInvalidDateOfBirth},
	}
	for _, c := range cases {
		if err := checkDateOfBirth(c.dob, now); !errors.Is(err, c.want) {
			t.Errorf("%s: checkDateOfBirth(%s) = %v, want %v", c.name, c.dob.Format(time.DateOnly), err, c.want)
		}
	}

	// Born on a leap day: 18 on March 1 of a common year, not on February 28.
	leap := day(2008, 2, 29)
	if err := checkDateOfBirth(leap, time.Date(2026, 2, 28, 12, 0, 0, 0, time.Local)); !errors.Is(err, ErrUnderage) {
		t.Errorf("leap day on Feb 28: %v, want ErrUnderage", err)
	}
	if err := checkDateOfBirth(leap, time.Date(2026, 3, 1, 12, 0, 0, 0, time.Local)); err != nil {
		t.Errorf("leap day on Mar 1: %v, want nil", err)
	}
}
