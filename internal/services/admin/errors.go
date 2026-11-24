// Package adminsvc holds the business logic of the admin dashboard API.
// Every state-changing operation takes an Actor and is recorded in the audit log.
package adminsvc

import "errors"

var (
	ErrInvalidCredentials  = errors.New("email or password is incorrect")
	ErrAccountLocked       = errors.New("too many failed sign-in attempts; try again later")
	ErrAccountInactive     = errors.New("this admin account is deactivated")
	ErrInvalidRefreshToken = errors.New("session expired; sign in again")
	ErrUnauthenticated     = errors.New("authentication required")

	ErrNotFound   = errors.New("not found")
	ErrValidation = errors.New("validation failed")
	ErrConflict   = errors.New("conflict")
	// ErrForbidden is an action the permission check allowed but a business
	// rule does not (e.g. granting more than you hold).
	ErrForbidden = errors.New("not allowed")
)
