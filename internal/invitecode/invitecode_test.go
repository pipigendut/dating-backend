package invitecode

import (
	"errors"
	"strings"
	"testing"
)

func TestNewMakesCodesFromTheAlphabet(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		c, err := New()
		if err != nil {
			t.Fatal(err)
		}
		if len(c) != Length {
			t.Fatalf("%q is not %d long", c, Length)
		}
		for _, r := range c {
			if !strings.ContainsRune(Alphabet, r) {
				t.Fatalf("%q has %q, outside the alphabet", c, r)
			}
		}
		if n, err := Normalize(c); err != nil || n != c {
			t.Fatalf("a new code does not read back: %q → %q, %v", c, n, err)
		}
		seen[c] = true
	}
	if len(seen) < 199 {
		t.Fatalf("only %d distinct codes in 200", len(seen))
	}
}

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"JZ4K-82QM":   "JZ4K82QM",
		"jz4k82qm":    "JZ4K82QM",
		" jz4k 82qm ": "JZ4K82QM",
	} {
		if got, err := Normalize(in); err != nil || got != want {
			t.Errorf("Normalize(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "JZ4K82Q", "JZ4K82QMX", "JZ4K-82Q0", "JZ4K82QI", "JZ4K82Q!"} {
		if _, err := Normalize(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("Normalize(%q) = %v, want ErrInvalid", bad, err)
		}
	}
	if Format("JZ4K82QM") != "JZ4K-82QM" {
		t.Fatal(Format("JZ4K82QM"))
	}
}
