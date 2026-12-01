// Package invitecode makes and reads event invite codes: 8 characters people
// type, shown as XXXX-XXXX. The alphabet leaves out characters that are easy
// to mistake for one another (0/O, 1/I/L), so 31^8 (about 850 billion) codes
// exist; looking one up is rate limited.
package invitecode

import (
	"crypto/rand"
	"errors"
	"math/big"
	"strings"
)

// Alphabet is the characters a code is made of.
const Alphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

// Length is how many characters a code has.
const Length = 8

// ErrInvalid: the text is not a code (wrong length or characters).
var ErrInvalid = errors.New("an invite code is 8 letters and digits")

// New makes a random code, stored and compared as Normalize returns it.
func New() (string, error) {
	max := big.NewInt(int64(len(Alphabet)))
	b := make([]byte, Length)
	for i := range b {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b[i] = Alphabet[n.Int64()]
	}
	return string(b), nil
}

// Normalize reads a code as typed: any case, with or without the dash or
// spaces. It refuses what cannot be a code.
func Normalize(s string) (string, error) {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if r == '-' || r == ' ' {
			continue
		}
		if !strings.ContainsRune(Alphabet, r) {
			return "", ErrInvalid
		}
		b.WriteRune(r)
	}
	if b.Len() != Length {
		return "", ErrInvalid
	}
	return b.String(), nil
}

// Format shows a code as XXXX-XXXX.
func Format(code string) string {
	if len(code) != Length {
		return code
	}
	return code[:4] + "-" + code[4:]
}
