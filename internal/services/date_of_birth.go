package services

import (
	"time"

	"github.com/pipigendut/dating-backend/internal/entities"
)

// checkDateOfBirth refuses a date of birth that makes the user younger than
// entities.MinimumAge on the server's date today (ErrUnderage), and one in the
// future or older than entities.MaximumAge (ErrInvalidDateOfBirth).
func checkDateOfBirth(dob, now time.Time) error {
	age := entities.AgeOn(dob, now)
	switch {
	case dob.After(now), age > entities.MaximumAge:
		return ErrInvalidDateOfBirth
	case age < entities.MinimumAge:
		return ErrUnderage
	}
	return nil
}
