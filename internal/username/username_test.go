package username

import (
	"errors"
	"regexp"
	"strings"
	"testing"
)

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"  @Rina.Putri ": "rina.putri",
		"BUDI_95":        "budi_95",
		"@@x":            "@x", // only one leading @ is dropped
	} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestValidate(t *testing.T) {
	for _, ok := range []string{"rina", "rina.putri", "budi_95", "abc", "a1_.b", strings.Repeat("a", 20)} {
		if err := Validate(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"", "ri", strings.Repeat("a", 21), // length
		"_rina", "1rina", ".rina", // must start with a letter
		"rina..putri", "rina.", // dots
		"Rina", "rina putri", "rina-putri", "rína", "@rina", // not normalized or not allowed
	} {
		if err := Validate(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestBase(t *testing.T) {
	for in, want := range map[string]string{
		"Rina Putri":                    "rina",
		"  José  ":                      "jose",
		"O'Brien":                       "obrien",
		"99 Budi":                       "user", // the first word has no letters
		"A":                             "user", // too short to tell anyone apart
		"":                              "user",
		"Muhammadabdurrahmansyah Putra": "muhammadabdurr", // cut, leaving room for digits
		"R2D2":                          "r2d2",
	} {
		if got := Base(in); got != want {
			t.Errorf("Base(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGenerateMakesValidFreeUsernames(t *testing.T) {
	shape := regexp.MustCompile(`^rina[0-9]{4}$`)
	got, err := Generate("Rina Putri", func(string) (bool, error) { return false, nil })
	if err != nil || !shape.MatchString(got) || Validate(got) != nil {
		t.Fatalf("Generate = %q, %v", got, err)
	}

	// Every 4-digit try is taken: it moves on to 5 digits.
	got, err = Generate("Rina", func(s string) (bool, error) { return len(s) == len("rina")+4, nil })
	if err != nil || len(got) != len("rina")+5 {
		t.Fatalf("with 4 digits taken: %q, %v", got, err)
	}

	long, err := Generate("Muhammadabdurrahmansyah", func(string) (bool, error) { return false, nil })
	if err != nil || Validate(long) != nil {
		t.Fatalf("a long name gave %q, %v", long, err)
	}

	if _, err := Generate("Rina", func(string) (bool, error) { return true, nil }); err == nil {
		t.Fatal("everything taken, yet a username came back")
	}
}
