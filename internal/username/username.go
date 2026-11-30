// Package username holds the rules for usernames: the handle a user gives an
// event organizer to be invited, so no one types or sees their email.
//
// A username is 3 to 20 characters of lowercase letters, digits, "_" and
// ".", starting with a letter, with no ".." and no "." at the end. It is
// stored lowercase, so matching ignores case. A new account gets one made
// from its first name plus digits; its owner can change it once every
// ChangeEvery.
package username

import (
	"crypto/rand"
	"errors"
	"math/big"
	"regexp"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

const (
	MinLength = 3
	MaxLength = 20
	// ChangeEvery is how long after a change the next one is allowed.
	ChangeEvery = 30 * 24 * time.Hour
)

// ErrInvalid: the username breaks the format.
var ErrInvalid = errors.New("a username is 3 to 20 letters, numbers, _ or ., starting with a letter")

var format = regexp.MustCompile(`^[a-z][a-z0-9_.]{2,19}$`)

// Normalize is s as stored and compared: trimmed, without a leading "@",
// lowercase.
func Normalize(s string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(s), "@"))
}

// Validate reports whether a normalized username follows the format.
func Validate(s string) error {
	if !format.MatchString(s) || strings.Contains(s, "..") || strings.HasSuffix(s, ".") {
		return ErrInvalid
	}
	return nil
}

// maxBase leaves room for the digits after it.
const maxBase = MaxLength - 6

// Base is what a generated username starts with: the first name's letters
// and digits, lowercase and without accents, from its first letter on; or
// "user" when nothing is left.
func Base(fullName string) string {
	first := strings.Fields(fullName)
	if len(first) == 0 {
		return "user"
	}
	var b strings.Builder
	for _, r := range norm.NFD.String(first[0]) {
		r = unicode.ToLower(r)
		switch {
		case r >= 'a' && r <= 'z':
			b.WriteRune(r)
		case r >= '0' && r <= '9' && b.Len() > 0:
			b.WriteRune(r)
		}
		if b.Len() == maxBase {
			break
		}
	}
	if b.Len() < 2 {
		return "user"
	}
	return b.String()
}

// attempts is how many random usernames are tried at each length of digits.
const attempts = 10

// Generate makes a free username from fullName: Base plus 4 random digits,
// then 5 and 6 when those keep being taken.
func Generate(fullName string, taken func(string) (bool, error)) (string, error) {
	base := Base(fullName)
	for digits := 4; digits <= 6; digits++ {
		for range attempts {
			candidate := base + randomDigits(digits)
			used, err := taken(candidate)
			if err != nil {
				return "", err
			}
			if !used {
				return candidate, nil
			}
		}
	}
	return "", errors.New("no free username found")
}

func randomDigits(n int) string {
	b := make([]byte, n)
	for i := range b {
		d, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			panic(err) // crypto/rand does not fail on supported platforms
		}
		b[i] = byte('0' + d.Int64())
	}
	return string(b)
}
