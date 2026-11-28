package dtov1

import (
	"strings"
	"testing"

	"github.com/gin-gonic/gin/binding"
)

func strPtr(s string) *string { return &s }

func interests(n int) *[]string {
	list := make([]string, n)
	for i := range list {
		list[i] = "interest"
	}
	return &list
}

// The app lets people pick 3 to 5 interests and write up to 500 characters
// of bio; requests that skip the app get the same rules.
func TestProfileLimits(t *testing.T) {
	cases := []struct {
		name  string
		req   UpdateProfileRequest
		valid bool
	}{
		{"nothing changed", UpdateProfileRequest{}, true},
		{"3 interests", UpdateProfileRequest{Interests: interests(3)}, true},
		{"5 interests", UpdateProfileRequest{Interests: interests(5)}, true},
		{"2 interests", UpdateProfileRequest{Interests: interests(2)}, false},
		{"6 interests", UpdateProfileRequest{Interests: interests(6)}, false},
		{"bio of 500", UpdateProfileRequest{Bio: strPtr(strings.Repeat("a", 500))}, true},
		// Characters, not bytes: 500 emoji are 2000 bytes.
		{"bio of 500 emoji", UpdateProfileRequest{Bio: strPtr(strings.Repeat("😀", 500))}, true},
		{"bio of 501", UpdateProfileRequest{Bio: strPtr(strings.Repeat("a", 501))}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := binding.Validator.ValidateStruct(&tc.req)
			if (err == nil) != tc.valid {
				t.Fatalf("valid = %v, want %v (err: %v)", err == nil, tc.valid, err)
			}
		})
	}
}

// The app sends the device with every sign-in and registration.
var phone = DeviceRequest{DeviceID: "phone-1"}

func TestRegistrationLimits(t *testing.T) {
	base := func() RegisterEmailRequest {
		return RegisterEmailRequest{Email: "a@b.co", Password: "password1", EmailToken: "t", Device: phone,
			RegistrationProfileRequest: RegistrationProfileRequest{FullName: "Ayu", DateOfBirth: "1998-01-01"}}
	}
	ok := base()
	ok.Interests = interests(4)
	if err := binding.Validator.ValidateStruct(&ok); err != nil {
		t.Fatalf("a valid registration was refused: %v", err)
	}
	few := base()
	few.Interests = interests(1)
	if binding.Validator.ValidateStruct(&few) == nil {
		t.Fatal("registration with 1 interest accepted")
	}

	// A Google or Apple sign-up has the same profile rules.
	long := ProviderRegisterRequest{SignupToken: "t", Device: phone, RegistrationProfileRequest: RegistrationProfileRequest{
		FullName: "Ayu", DateOfBirth: "1998-01-01", Bio: strPtr(strings.Repeat("a", 501))}}
	if binding.Validator.ValidateStruct(&long) == nil {
		t.Fatal("Google registration with a 501-character bio accepted")
	}
}
